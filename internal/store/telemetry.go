package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/policy"
)

const topologyCap = 64

// SampleEvent is one monitor-sample delta (protocol.md 7.8).
type SampleEvent struct {
	ID          int64     `json:"id"`
	ClientID    string    `json:"-"`
	Port        int       `json:"port"`
	IP          string    `json:"ip"`
	MAC         string    `json:"mac,omitempty"`
	Count       int64     `json:"count"`
	Blacklisted int64     `json:"blacklisted"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	ReceivedAt  time.Time `json:"received_at"`
}

// SampleFilter selects stored sample deltas. Times apply to last_seen.
type SampleFilter struct {
	IP       string
	Port     int
	From, To time.Time
	Limit    int
	Offset   int
}

// SessionPort is one listening port in the latest sessions_report (protocol.md 7.9).
type SessionPort struct {
	Port           int   `json:"port"`
	TCPEstablished int64 `json:"tcp_established"`
	UDP            int64 `json:"udp"`
	Sources        int64 `json:"sources"`
	ReportedAt     time.Time
}

// EgressDport is one destination port in an egress summary.
type EgressDport struct {
	DPort       int   `json:"dport"`
	NewTCP      int64 `json:"new_tcp"`
	NewUDP      int64 `json:"new_udp"`
	Established int64 `json:"established"`
}

// EgressSummary is the latest outbound counter snapshot (protocol.md 7.10).
type EgressSummary struct {
	IntervalSecs int           `json:"interval_secs"`
	NewTCP       int64         `json:"new_tcp"`
	NewUDP       int64         `json:"new_udp"`
	Established  int64         `json:"established"`
	ByDPort      []EgressDport `json:"by_dport"`
	ReportedAt   time.Time     `json:"reported_at"`
}

// SamplingHealth is the latest NFLOG health report (protocol.md 7.11).
type SamplingHealth struct {
	Available           bool      `json:"available"`
	NflogGroup          *int      `json:"nflog_group"`
	AccessRate          int64     `json:"access_rate"`
	AccessEventsEnabled bool      `json:"access_events_enabled"`
	Overruns            int64     `json:"overruns"`
	ReportedAt          time.Time `json:"reported_at"`
}

// Topology is the detected gateway MACs and Docker bridge nets.
type Topology struct {
	GatewayMACs []string  `json:"gateway_macs"`
	DockerNets  []string  `json:"docker_nets"`
	ReportedAt  time.Time `json:"reported_at"`
}

// AddSampleEvents stores one samples_events message. dropped follows the
// same first-chunk rule as access_events.
func (s *Store) AddSampleEvents(ctx context.Context, clientID string, evs []SampleEvent, dropped int64, now time.Time, burst time.Duration) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	if err := insertSampleEvents(ctx, tx, clientID, evs); err != nil {
		return err
	}
	if err := noteSampleOverflow(ctx, tx, clientID, dropped, now, burst); err != nil {
		return err
	}
	return tx.Commit()
}

func insertSampleEvents(ctx context.Context, tx *sql.Tx, clientID string, evs []SampleEvent) error {
	const q = `INSERT INTO sample_events (client_id, port, ip, mac, count, blacklisted, first_seen, last_seen, received_at)
		VALUES (?,?,?,?,?,?,?,?,?)`
	for _, e := range evs {
		_, err := tx.ExecContext(ctx, q, clientID, e.Port, e.IP, e.MAC, e.Count, e.Blacklisted,
			e.FirstSeen.Unix(), e.LastSeen.Unix(), e.ReceivedAt.Unix())
		if err != nil {
			return err
		}
	}
	return nil
}

func noteSampleOverflow(ctx context.Context, tx *sql.Tx, clientID string, dropped int64, now time.Time, burst time.Duration) error {
	if dropped == 0 && burst > 0 {
		var prevAt int64
		err := tx.QueryRowContext(ctx, `SELECT at FROM sample_overflow WHERE client_id=?`, clientID).Scan(&prevAt)
		if err == nil && now.Sub(time.Unix(prevAt, 0)) < burst {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO sample_overflow (client_id, dropped, at) VALUES (?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET dropped=excluded.dropped, at=excluded.at`,
		clientID, dropped, now.Unix())
	return err
}

// SampleOverflow returns the latest samples_events overflow count.
func (s *Store) SampleOverflow(ctx context.Context, clientID string) (int64, time.Time, error) {
	var dropped, at int64
	err := s.DB.QueryRowContext(ctx, `SELECT dropped, at FROM sample_overflow WHERE client_id=?`, clientID).Scan(&dropped, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, nil
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	return dropped, ut(at), nil
}

// QuerySampleEvents returns matching deltas newest first plus the total count.
func (s *Store) QuerySampleEvents(ctx context.Context, clientID string, f SampleFilter) ([]SampleEvent, int, error) {
	where, args := sampleWhere(clientID, f)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sample_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, client_id, port, ip, mac, count, blacklisted, first_seen, last_seen, received_at
		FROM sample_events`+where+` ORDER BY last_seen DESC, count DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := scanSampleEvents(rows)
	return out, total, err
}

func sampleWhere(clientID string, f SampleFilter) (string, []any) {
	conds := []string{"client_id=?"}
	args := []any{clientID}
	add := func(c string, v any) { conds = append(conds, c); args = append(args, v) }
	if f.IP != "" {
		add("ip=?", f.IP)
	}
	if f.Port != 0 {
		add("port=?", f.Port)
	}
	if !f.From.IsZero() {
		add("last_seen>=?", f.From.Unix())
	}
	if !f.To.IsZero() {
		add("last_seen<=?", f.To.Unix())
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func scanSampleEvents(rows *sql.Rows) ([]SampleEvent, error) {
	out := []SampleEvent{}
	for rows.Next() {
		var e SampleEvent
		var first, last, recv int64
		if err := rows.Scan(&e.ID, &e.ClientID, &e.Port, &e.IP, &e.MAC, &e.Count, &e.Blacklisted, &first, &last, &recv); err != nil {
			return nil, err
		}
		e.FirstSeen, e.LastSeen, e.ReceivedAt = ut(first), ut(last), ut(recv)
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeSampleEvents deletes sample deltas and overflow marks older than t.
func (s *Store) PurgeSampleEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sample_events WHERE received_at<?`, before.Unix())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM sample_overflow WHERE at<?`, before.Unix())
	return n, err
}

// ReplaceSessions stores the latest sessions_report, replacing the previous snapshot.
func (s *Store) ReplaceSessions(ctx context.Context, clientID string, rows []SessionPort, at time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_ports WHERE client_id=?`, clientID); err != nil {
		return err
	}
	const q = `INSERT INTO session_ports (client_id, port, tcp_established, udp, sources, reported_at) VALUES (?,?,?,?,?,?)`
	for _, row := range rows {
		if _, err := tx.ExecContext(ctx, q, clientID, row.Port, row.TCPEstablished, row.UDP, row.Sources, at.Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SessionPorts returns the latest inbound session counts for a client.
func (s *Store) SessionPorts(ctx context.Context, clientID string) ([]SessionPort, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT port, tcp_established, udp, sources, reported_at
		FROM session_ports WHERE client_id=? ORDER BY port`, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionPort{}
	for rows.Next() {
		var p SessionPort
		var at int64
		if err := rows.Scan(&p.Port, &p.TCPEstablished, &p.UDP, &p.Sources, &at); err != nil {
			return nil, err
		}
		p.ReportedAt = ut(at)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveEgressSummary replaces the latest outbound summary for a client.
func (s *Store) SaveEgressSummary(ctx context.Context, clientID string, sum EgressSummary) error {
	raw, err := json.Marshal(sum.ByDPort)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO egress_summary
		(client_id, interval_secs, new_tcp, new_udp, established, by_dport, reported_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET interval_secs=excluded.interval_secs, new_tcp=excluded.new_tcp,
			new_udp=excluded.new_udp, established=excluded.established, by_dport=excluded.by_dport,
			reported_at=excluded.reported_at`,
		clientID, sum.IntervalSecs, sum.NewTCP, sum.NewUDP, sum.Established, string(raw), sum.ReportedAt.Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

// EgressSummary returns the latest summary. ok is false when none was stored.
func (s *Store) EgressSummary(ctx context.Context, clientID string) (EgressSummary, bool, error) {
	var sum EgressSummary
	var raw string
	var at int64
	err := s.DB.QueryRowContext(ctx, `SELECT interval_secs, new_tcp, new_udp, established, by_dport, reported_at
		FROM egress_summary WHERE client_id=?`, clientID).Scan(&sum.IntervalSecs, &sum.NewTCP, &sum.NewUDP, &sum.Established, &raw, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return EgressSummary{}, false, nil
	}
	if err != nil {
		return EgressSummary{}, false, err
	}
	if err := json.Unmarshal([]byte(raw), &sum.ByDPort); err != nil {
		return EgressSummary{}, false, err
	}
	if sum.ByDPort == nil {
		sum.ByDPort = []EgressDport{}
	}
	sum.ReportedAt = ut(at)
	return sum, true, nil
}

// SaveSamplingHealth replaces the latest NFLOG health report.
func (s *Store) SaveSamplingHealth(ctx context.Context, clientID string, h SamplingHealth) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	var group any
	if h.NflogGroup != nil {
		group = *h.NflogGroup
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sampling_health
		(client_id, available, nflog_group, access_rate, access_events_enabled, overruns, reported_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET available=excluded.available, nflog_group=excluded.nflog_group,
			access_rate=excluded.access_rate, access_events_enabled=excluded.access_events_enabled,
			overruns=excluded.overruns, reported_at=excluded.reported_at`,
		clientID, b2i(h.Available), group, h.AccessRate, b2i(h.AccessEventsEnabled), h.Overruns, h.ReportedAt.Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SamplingHealth returns the latest report. ok is false when none was stored.
func (s *Store) SamplingHealth(ctx context.Context, clientID string) (SamplingHealth, bool, error) {
	var h SamplingHealth
	var available, enabled int
	var group sql.NullInt64
	var at int64
	err := s.DB.QueryRowContext(ctx, `SELECT available, nflog_group, access_rate, access_events_enabled, overruns, reported_at
		FROM sampling_health WHERE client_id=?`, clientID).Scan(&available, &group, &h.AccessRate, &enabled, &h.Overruns, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return SamplingHealth{}, false, nil
	}
	if err != nil {
		return SamplingHealth{}, false, err
	}
	h.Available, h.AccessEventsEnabled = available != 0, enabled != 0
	if group.Valid {
		n := int(group.Int64)
		h.NflogGroup = &n
	}
	h.ReportedAt = ut(at)
	return h, true, nil
}

// ApplyTopology merges detected gateway MACs and Docker nets.
// A nil raw value leaves that side unchanged. Invalid entries are dropped.
func (s *Store) ApplyTopology(ctx context.Context, clientID string, macs, nets json.RawMessage, at time.Time) error {
	macList, macOK := decodeStringList(macs)
	netList, netOK := decodeStringList(nets)
	if !macOK && !netOK {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	cur, err := loadTopology(ctx, tx, clientID)
	if err != nil {
		return err
	}
	if macOK {
		cur.GatewayMACs = cleanMACs(macList)
	}
	if netOK {
		cur.DockerNets = cleanNets(netList)
	}
	cur.ReportedAt = at
	if err := saveTopology(ctx, tx, clientID, cur); err != nil {
		return err
	}
	return tx.Commit()
}

// Topology returns the latest detected topology. Missing sides are empty slices.
func (s *Store) Topology(ctx context.Context, clientID string) (Topology, error) {
	cur, err := loadTopology(ctx, s.DB, clientID)
	if err != nil || cur.ReportedAt.IsZero() {
		cur.GatewayMACs, cur.DockerNets = orEmpty(cur.GatewayMACs), orEmpty(cur.DockerNets)
	}
	return cur, err
}

func loadTopology(ctx context.Context, q rowQuery, clientID string) (Topology, error) {
	var rawMac, rawNet string
	var at int64
	err := q.QueryRowContext(ctx, `SELECT gateway_macs, docker_nets, reported_at FROM client_topology WHERE client_id=?`, clientID).
		Scan(&rawMac, &rawNet, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Topology{GatewayMACs: []string{}, DockerNets: []string{}}, nil
	}
	if err != nil {
		return Topology{}, err
	}
	var t Topology
	_ = json.Unmarshal([]byte(rawMac), &t.GatewayMACs)
	_ = json.Unmarshal([]byte(rawNet), &t.DockerNets)
	t.GatewayMACs, t.DockerNets = orEmpty(t.GatewayMACs), orEmpty(t.DockerNets)
	t.ReportedAt = ut(at)
	return t, nil
}

type rowQuery interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func saveTopology(ctx context.Context, tx *sql.Tx, clientID string, t Topology) error {
	macs, err := json.Marshal(orEmpty(t.GatewayMACs))
	if err != nil {
		return err
	}
	nets, err := json.Marshal(orEmpty(t.DockerNets))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO client_topology (client_id, gateway_macs, docker_nets, reported_at)
		VALUES (?,?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET gateway_macs=excluded.gateway_macs, docker_nets=excluded.docker_nets,
			reported_at=excluded.reported_at`, clientID, string(macs), string(nets), t.ReportedAt.Unix())
	return err
}

func decodeStringList(raw json.RawMessage) ([]string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, false
	}
	var out []string
	if json.Unmarshal(raw, &out) != nil {
		return nil, false
	}
	return out, true
}

func cleanMACs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		mac, err := policy.NormalizeMAC(s)
		if err != nil || seen[mac] {
			continue
		}
		seen[mac] = true
		out = append(out, mac)
		if len(out) == topologyCap {
			break
		}
	}
	return out
}

func cleanNets(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		p, err := netip.ParsePrefix(s)
		if err != nil || !p.Addr().Is4() {
			continue
		}
		p = p.Masked()
		if seen[p.String()] {
			continue
		}
		seen[p.String()] = true
		out = append(out, p.String())
		if len(out) == topologyCap {
			break
		}
	}
	return out
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
