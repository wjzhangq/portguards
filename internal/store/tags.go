package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const tagNameMax = 64

var (
	// ErrTagName means a group or value name is empty or longer than 64 bytes.
	ErrTagName = errors.New("invalid tag name")
	// ErrTagSingle means a single-select group was given more than one value.
	ErrTagSingle = errors.New("single-select tag group")
	// ErrTagMulti means a group still has clients with more than one value.
	ErrTagMulti = errors.New("tag group has multiple values")
	// ErrTagValue means a value id does not exist.
	ErrTagValue = errors.New("unknown tag value")
)

// TagGroup is one tag dimension, such as location or owner.
type TagGroup struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Multi     bool       `json:"multi"`
	CreatedAt time.Time  `json:"created_at"`
	Values    []TagValue `json:"values"`
}

// TagValue is one choice inside a group. Count is the number of clients using it.
type TagValue struct {
	ID        int64     `json:"id"`
	GroupID   int64     `json:"group_id"`
	Name      string    `json:"name"`
	Count     int       `json:"count"`
	CreatedAt time.Time `json:"created_at"`
}

// ClientTag is one value assigned to a client.
type ClientTag struct {
	GroupID int64  `json:"group_id"`
	Group   string `json:"group"`
	Multi   bool   `json:"multi"`
	ValueID int64  `json:"value_id"`
	Value   string `json:"value"`
}

// CleanTagName trims a tag name and rejects empty or overlong names.
func CleanTagName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > tagNameMax {
		return "", ErrTagName
	}
	return name, nil
}

// CreateTagGroup inserts a group. A duplicate name returns ErrConflict.
func (s *Store) CreateTagGroup(ctx context.Context, name string, multi bool) (TagGroup, error) {
	name, err := CleanTagName(name)
	if err != nil {
		return TagGroup{}, err
	}
	now := time.Now().Unix()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO tag_groups (name, multi, created_at) VALUES (?,?,?)`,
		name, b2i(multi), now)
	if err != nil {
		return TagGroup{}, mapErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return TagGroup{}, err
	}
	return TagGroup{ID: id, Name: name, Multi: multi, CreatedAt: time.Unix(now, 0), Values: []TagValue{}}, nil
}

const tagGroupSQL = `SELECT g.id, g.name, g.multi, g.created_at, v.id, v.name, v.created_at, COUNT(ct.client_id)
	FROM tag_groups g
	LEFT JOIN tag_values v ON v.group_id = g.id
	LEFT JOIN client_tags ct ON ct.value_id = v.id
	GROUP BY g.id, v.id
	ORDER BY g.id, v.id`

// ListTagGroups returns every group with its values and client counts.
func (s *Store) ListTagGroups(ctx context.Context) ([]TagGroup, error) {
	rows, err := s.DB.QueryContext(ctx, tagGroupSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTagGroups(rows)
}

func scanTagGroups(rows *sql.Rows) ([]TagGroup, error) {
	out := []TagGroup{}
	var cur *TagGroup
	for rows.Next() {
		g, v, ok, err := scanTagGroupRow(rows)
		if err != nil {
			return nil, err
		}
		if cur == nil || cur.ID != g.ID {
			if cur != nil {
				out = append(out, *cur)
			}
			g.Values = []TagValue{}
			cur = &g
		}
		if ok {
			cur.Values = append(cur.Values, v)
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out, rows.Err()
}

func scanTagGroupRow(rows *sql.Rows) (TagGroup, TagValue, bool, error) {
	var g TagGroup
	var multi, count int
	var created int64
	var vid, vcreated sql.NullInt64
	var vname sql.NullString
	if err := rows.Scan(&g.ID, &g.Name, &multi, &created, &vid, &vname, &vcreated, &count); err != nil {
		return TagGroup{}, TagValue{}, false, err
	}
	g.Multi = multi != 0
	g.CreatedAt = time.Unix(created, 0)
	if !vid.Valid {
		return g, TagValue{}, false, nil
	}
	v := TagValue{ID: vid.Int64, GroupID: g.ID, Name: vname.String, Count: count}
	v.CreatedAt = time.Unix(vcreated.Int64, 0)
	return g, v, true, nil
}

// UpdateTagGroup changes the name, the multi flag, or both.
// Turning multi off while a client still has several values returns ErrTagMulti.
func (s *Store) UpdateTagGroup(ctx context.Context, id int64, name *string, multi *bool) error {
	if name == nil && multi == nil {
		return nil
	}
	if multi != nil && !*multi {
		if err := s.tagGroupSingleOK(ctx, id); err != nil {
			return err
		}
	}
	clean := ""
	if name != nil {
		var err error
		if clean, err = CleanTagName(*name); err != nil {
			return err
		}
	}
	return writeTagGroup(ctx, s, id, name != nil, clean, multi)
}

func (s *Store) tagGroupSingleOK(ctx context.Context, groupID int64) error {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
		SELECT ct.client_id FROM client_tags ct
		JOIN tag_values v ON v.id = ct.value_id
		WHERE v.group_id = ?
		GROUP BY ct.client_id HAVING COUNT(*) > 1)`, groupID).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrTagMulti
	}
	return nil
}

func writeTagGroup(ctx context.Context, s *Store, id int64, hasName bool, name string, multi *bool) error {
	switch {
	case hasName && multi != nil:
		return affected(s.DB.ExecContext(ctx, `UPDATE tag_groups SET name=?, multi=? WHERE id=?`, name, b2i(*multi), id))
	case hasName:
		return affected(s.DB.ExecContext(ctx, `UPDATE tag_groups SET name=? WHERE id=?`, name, id))
	default:
		return affected(s.DB.ExecContext(ctx, `UPDATE tag_groups SET multi=? WHERE id=?`, b2i(*multi), id))
	}
}

// DeleteTagGroup removes the group, its values, and their assignments.
func (s *Store) DeleteTagGroup(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM tag_groups WHERE id=?`, id))
}

// CreateTagValue adds a choice to a group. Missing group returns ErrNotFound.
func (s *Store) CreateTagValue(ctx context.Context, groupID int64, name string) (TagValue, error) {
	name, err := CleanTagName(name)
	if err != nil {
		return TagValue{}, err
	}
	if err := s.groupExists(ctx, groupID); err != nil {
		return TagValue{}, err
	}
	now := time.Now().Unix()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO tag_values (group_id, name, created_at) VALUES (?,?,?)`,
		groupID, name, now)
	if err != nil {
		return TagValue{}, mapErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return TagValue{}, err
	}
	return TagValue{ID: id, GroupID: groupID, Name: name, CreatedAt: time.Unix(now, 0)}, nil
}

func (s *Store) groupExists(ctx context.Context, id int64) error {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tag_groups WHERE id=?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameTagValue changes a value's name within its group.
func (s *Store) RenameTagValue(ctx context.Context, id int64, name string) error {
	name, err := CleanTagName(name)
	if err != nil {
		return err
	}
	return affected(s.DB.ExecContext(ctx, `UPDATE tag_values SET name=? WHERE id=?`, name, id))
}

// DeleteTagValue removes a value and the assignments that use it.
func (s *Store) DeleteTagValue(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM tag_values WHERE id=?`, id))
}

// SetClientTags replaces every tag on a client. Unknown ids return ErrTagValue.
// A single-select group given two values returns ErrTagSingle.
func (s *Store) SetClientTags(ctx context.Context, clientID string, valueIDs []int64) error {
	if _, err := s.ClientByID(ctx, clientID); err != nil {
		return err
	}
	ids := uniqueIDs(valueIDs)
	meta, err := s.tagValueMeta(ctx, ids)
	if err != nil {
		return err
	}
	if len(meta) != len(ids) {
		return ErrTagValue
	}
	if err := singleSelectOK(meta); err != nil {
		return err
	}
	return s.replaceClientTags(ctx, clientID, ids)
}

type tagMeta struct {
	groupID int64
	multi   bool
}

func (s *Store) tagValueMeta(ctx context.Context, ids []int64) ([]tagMeta, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	q := `SELECT v.group_id, g.multi FROM tag_values v JOIN tag_groups g ON g.id = v.group_id WHERE v.id IN (` +
		placeholders(len(ids)) + `)`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tagMeta
	for rows.Next() {
		var m tagMeta
		var multi int
		if err := rows.Scan(&m.groupID, &multi); err != nil {
			return nil, err
		}
		m.multi = multi != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func singleSelectOK(rows []tagMeta) error {
	n := map[int64]int{}
	multi := map[int64]bool{}
	for _, r := range rows {
		n[r.groupID]++
		multi[r.groupID] = r.multi
	}
	for gid, c := range n {
		if !multi[gid] && c > 1 {
			return ErrTagSingle
		}
	}
	return nil
}

func (s *Store) replaceClientTags(ctx context.Context, clientID string, ids []int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM client_tags WHERE client_id=?`, clientID); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO client_tags (client_id, value_id) VALUES (?,?)`, clientID, id); err != nil {
			return mapErr(err)
		}
	}
	return tx.Commit()
}

// ListClientTags returns assignments keyed by client id.
func (s *Store) ListClientTags(ctx context.Context) (map[string][]ClientTag, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT ct.client_id, g.id, g.name, g.multi, v.id, v.name
		FROM client_tags ct
		JOIN tag_values v ON v.id = ct.value_id
		JOIN tag_groups g ON g.id = v.group_id
		ORDER BY g.id, v.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanClientTags(rows)
}

func scanClientTags(rows *sql.Rows) (map[string][]ClientTag, error) {
	out := map[string][]ClientTag{}
	for rows.Next() {
		var clientID string
		var t ClientTag
		var multi int
		if err := rows.Scan(&clientID, &t.GroupID, &t.Group, &multi, &t.ValueID, &t.Value); err != nil {
			return nil, err
		}
		t.Multi = multi != 0
		out[clientID] = append(out[clientID], t)
	}
	return out, rows.Err()
}

func uniqueIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func placeholders(n int) string {
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}
