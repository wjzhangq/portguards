package web

import (
	"errors"
	"net/http"

	"github.com/wjzhangq/portguards/internal/store"
)

func (s *Server) listTagGroups(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	groups, err := s.Store.ListTagGroups(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, groups)
	return nil
}

func (s *Server) createTagGroup(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Name  string `json:"name"`
		Multi bool   `json:"multi"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	g, err := s.Store.CreateTagGroup(r.Context(), in.Name, in.Multi)
	if err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, "", "tag_group_create", in, nil)
	writeJSON(w, http.StatusOK, g)
	return nil
}

func (s *Server) patchTagGroup(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathInt64(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Name  *string `json:"name"`
		Multi *bool   `json:"multi"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Store.UpdateTagGroup(r.Context(), id, in.Name, in.Multi); err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, "", "tag_group_update", map[string]any{"id": id, "name": in.Name, "multi": in.Multi}, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) deleteTagGroup(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathInt64(r, "id")
	if err != nil {
		return err
	}
	if err := s.Store.DeleteTagGroup(r.Context(), id); err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, "", "tag_group_delete", map[string]any{"id": id}, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) createTagValue(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	groupID, err := pathInt64(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	v, err := s.Store.CreateTagValue(r.Context(), groupID, in.Name)
	if err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, "", "tag_value_create", map[string]any{"group_id": groupID, "name": v.Name}, nil)
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) patchTagValue(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathInt64(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Store.RenameTagValue(r.Context(), id, in.Name); err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, "", "tag_value_update", map[string]any{"id": id, "name": in.Name}, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) deleteTagValue(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathInt64(r, "id")
	if err != nil {
		return err
	}
	if err := s.Store.DeleteTagValue(r.Context(), id); err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, "", "tag_value_delete", map[string]any{"id": id}, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) putClientTags(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	var in struct {
		ValueIDs []int64 `json:"value_ids"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Store.SetClientTags(r.Context(), c.ID, in.ValueIDs); err != nil {
		return tagErr(err)
	}
	s.audit(r, rc, c.ID, "client_tags", in, nil)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func tagErr(err error) error {
	switch {
	case errors.Is(err, store.ErrTagName):
		return badRequest("名称不能为空，且不能超过 64 字节")
	case errors.Is(err, store.ErrTagSingle):
		return badRequest("该分组不允许多选")
	case errors.Is(err, store.ErrTagValue):
		return badRequest("标签不存在")
	case errors.Is(err, store.ErrConflict):
		return errf(http.StatusConflict, "conflict", "名称已存在")
	case errors.Is(err, store.ErrTagMulti):
		return errf(http.StatusConflict, "conflict", "已有客户端选择了多个值，请先调整后再关闭多选")
	case errors.Is(err, store.ErrNotFound):
		return errf(http.StatusNotFound, "not_found", "不存在")
	default:
		return err
	}
}
