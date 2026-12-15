package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/store"
)

// ClientView is the admin representation of a client (PRD 4.1).
type ClientView struct {
	*store.Client
	Online              bool      `json:"online"`
	SyncState           string    `json:"sync_state"` // synced / pending / failed
	SuspectedDuplicates []string  `json:"suspected_duplicates"`
	Live                *hub.Live `json:"live,omitempty"`
	LastSeen            any       `json:"last_seen_at"`
	ApprovedAt          any       `json:"approved_at"`
	// Detected topology. Distinct from policy.gateway_macs.
	GatewayMACs []string          `json:"gateway_macs,omitempty"`
	DockerNets  []string          `json:"docker_nets,omitempty"`
	Tags        []store.ClientTag `json:"tags"`
}

// attachWarnings copies online policy warnings onto the list view.
// Ports and process snapshots stay off this payload.
func attachWarnings(v *ClientView, h *hub.Hub) {
	live := h.LiveState(v.ID)
	if live == nil || len(live.Warnings) == 0 {
		return
	}
	v.Live = &hub.Live{Warnings: live.Warnings}
}

func syncState(c *store.Client) string {
	switch {
	case c.SyncError != "":
		return "failed"
	case c.Revision != c.AppliedRevision:
		return "pending"
	}
	return "synced"
}

// ClientViews builds views for all clients; shared with the REST API.
func ClientViews(ctx context.Context, st *store.Store, h *hub.Hub, rows []store.Client) ([]ClientView, error) {
	tags, err := st.ListClientTags(ctx)
	if err != nil {
		return nil, err
	}
	byMachine := map[string][]string{}
	for _, c := range rows {
		if c.MachineID != "" {
			byMachine[c.MachineID] = append(byMachine[c.MachineID], c.ID)
		}
	}
	out := make([]ClientView, 0, len(rows))
	for i := range rows {
		c := &rows[i]
		v := ClientView{Client: c, Online: h.Online(c.ID), SyncState: syncState(c),
			SuspectedDuplicates: []string{}, Tags: clientTagsOf(tags, c.ID),
			LastSeen: nullTime(c.LastSeenAt), ApprovedAt: nullTime(c.ApprovedAt)}
		for _, other := range byMachine[c.MachineID] {
			if other != c.ID {
				v.SuspectedDuplicates = append(v.SuspectedDuplicates, other)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func clientTagsOf(all map[string][]store.ClientTag, id string) []store.ClientTag {
	if t := all[id]; t != nil {
		return t
	}
	return []store.ClientTag{}
}

func (s *Server) listClients(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	rows, err := s.Store.ListClients(r.Context())
	if err != nil {
		return err
	}
	views, err := ClientViews(r.Context(), s.Store, s.Hub, rows)
	if err != nil {
		return err
	}
	for i := range views {
		views[i].Policy = nil // list stays small; the detail endpoint has it
		attachWarnings(&views[i], s.Hub)
	}
	writeJSON(w, http.StatusOK, views)
	return nil
}

// loadClient returns the client named by the {id} path value.
func (s *Server) loadClient(r *http.Request) (*store.Client, error) {
	c, err := s.Store.ClientByID(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, errf(http.StatusNotFound, "not_found", "客户端不存在")
	}
	return c, err
}

func (s *Server) getClient(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	all, err := s.Store.ListClients(r.Context())
	if err != nil {
		return err
	}
	views, err := ClientViews(r.Context(), s.Store, s.Hub, all)
	if err != nil {
		return err
	}
	for _, v := range views {
		if v.ID == c.ID {
			v.Live = s.Hub.LiveState(c.ID)
			if err := s.attachTopology(r, &v); err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, v)
			return nil
		}
	}
	return errf(http.StatusNotFound, "not_found", "客户端不存在")
}

func (s *Server) attachTopology(r *http.Request, v *ClientView) error {
	topo, err := s.Store.Topology(r.Context(), v.ID)
	if err != nil {
		return err
	}
	v.GatewayMACs = topo.GatewayMACs
	v.DockerNets = topo.DockerNets
	return nil
}

func (s *Server) patchClient(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	var in struct {
		Remark      *string `json:"remark"`
		SelfService *bool   `json:"self_service"`
		ClearAlert  bool    `json:"clear_alert"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	f := store.Fields{}
	if in.Remark != nil {
		if len(*in.Remark) > 128 {
			return badRequest("备注名不能超过 128 字节")
		}
		f["remark"] = *in.Remark
	}
	if in.SelfService != nil {
		f["self_service"] = *in.SelfService
	}
	if in.ClearAlert {
		f["alert"] = ""
	}
	if err := s.Store.UpdateClientFields(r.Context(), c.ID, f); err != nil {
		return err
	}
	s.audit(r, rc, c.ID, "client_update", in, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) deleteClient(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	if s.Hub.Online(c.ID) {
		return errf(http.StatusConflict, "online", "只能删除离线客户端的记录")
	}
	if err := s.Store.DeleteClient(r.Context(), c.ID); err != nil {
		return err
	}
	s.audit(r, rc, c.ID, "client_delete", map[string]string{"mac": c.MAC, "client_ip": c.ClientIP}, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func rawOrNull(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	return b
}
