package web

import (
	"strconv"
	"strings"
	"testing"
)

type tagGroupJSON struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Multi  bool   `json:"multi"`
	Values []struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Count int    `json:"count"`
	} `json:"values"`
}

func TestTagGroupCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	if code, _ := e.login("bob").do("GET", "/api/web/tag-groups", nil, nil); code != 403 {
		t.Fatalf("bob list: %d", code)
	}
	groups := listTagGroups(t, adm)
	if len(groups) != 2 || groups[0].Name != "地点" || groups[1].Name != "负责人" || groups[0].Multi {
		t.Fatalf("seed: %+v", groups)
	}
	var created tagGroupJSON
	code, body := adm.do("POST", "/api/web/tag-groups", map[string]any{"name": " 环境 ", "multi": true}, &created)
	if code != 200 || created.Name != "环境" || !created.Multi || created.ID == 0 {
		t.Fatalf("create: %d %s", code, body)
	}
	if code, _ := adm.do("POST", "/api/web/tag-groups", map[string]any{"name": "地点"}, nil); code != 409 {
		t.Fatalf("dup: %d", code)
	}
	path := "/api/web/tag-groups/" + strconv.FormatInt(created.ID, 10)
	if code, body := adm.do("PATCH", path, map[string]any{"name": "业务线"}, nil); code != 200 {
		t.Fatalf("rename: %d %s", code, body)
	}
	if code, _ := adm.do("DELETE", path, nil, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := adm.do("DELETE", path, nil, nil); code != 404 {
		t.Fatalf("delete twice: %d", code)
	}
}

func TestTagAssignHTTP(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.2.0.1", "m-tag", nil)
	if code, body := adm.do("GET", "/api/web/clients/"+id, nil, nil); code != 200 || !strings.Contains(body, `"tags":[]`) {
		t.Fatalf("empty tags: %d %s", code, body)
	}
	loc := tagGroupByName(t, adm, "地点")
	base := "/api/web/tag-groups/" + strconv.FormatInt(loc.ID, 10) + "/values"
	bj := createTagValue(t, adm, base, "北京")
	sh := createTagValue(t, adm, base, "上海")
	path := "/api/web/clients/" + id + "/tags"
	if code, body := adm.do("PUT", path, map[string]any{"value_ids": []int64{bj, sh}}, nil); code != 400 {
		t.Fatalf("two locations: %d %s", code, body)
	}
	if code, body := adm.do("PUT", path, map[string]any{"value_ids": []int64{bj}}, nil); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	assertClientTag(t, adm, id, "北京")
	if code, _ := adm.do("PUT", path, map[string]any{"value_ids": []int64{99999}}, nil); code != 400 {
		t.Fatalf("unknown: %d", code)
	}
	if code, _ := e.login("bob").do("PUT", path, map[string]any{"value_ids": []int64{bj}}, nil); code != 403 {
		t.Fatalf("bob put: %d", code)
	}
}

func TestTagNamesAndMulti(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.2.0.2", "m-tag2", nil)
	loc := tagGroupByName(t, adm, "地点")
	base := "/api/web/tag-groups/" + strconv.FormatInt(loc.ID, 10) + "/values"
	if code, _ := adm.do("POST", base, map[string]string{"name": "  "}, nil); code != 400 {
		t.Fatalf("blank: %d", code)
	}
	if code, _ := adm.do("POST", base, map[string]string{"name": strings.Repeat("a", 65)}, nil); code != 400 {
		t.Fatalf("long: %d", code)
	}
	var g tagGroupJSON
	if code, body := adm.do("POST", "/api/web/tag-groups", map[string]any{"name": "环境", "multi": true}, &g); code != 200 {
		t.Fatalf("group: %d %s", code, body)
	}
	values := "/api/web/tag-groups/" + strconv.FormatInt(g.ID, 10) + "/values"
	a := createTagValue(t, adm, values, "prod")
	b := createTagValue(t, adm, values, "test")
	if code, body := adm.do("PUT", "/api/web/clients/"+id+"/tags", map[string]any{"value_ids": []int64{a, b}}, nil); code != 200 {
		t.Fatalf("multi assign: %d %s", code, body)
	}
	off := false
	code, body := adm.do("PATCH", "/api/web/tag-groups/"+strconv.FormatInt(g.ID, 10), map[string]any{"multi": off}, nil)
	if code != 409 || !strings.Contains(body, "多个值") {
		t.Fatalf("disable multi: %d %s", code, body)
	}
	got := tagGroupByName(t, adm, "环境")
	if len(got.Values) != 2 || got.Values[0].Count != 1 || got.Values[1].Count != 1 {
		t.Fatalf("counts: %+v", got.Values)
	}
}

func listTagGroups(t *testing.T, c *client) []tagGroupJSON {
	t.Helper()
	var groups []tagGroupJSON
	if code, body := c.do("GET", "/api/web/tag-groups", nil, &groups); code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}
	return groups
}

func tagGroupByName(t *testing.T, c *client, name string) tagGroupJSON {
	t.Helper()
	for _, g := range listTagGroups(t, c) {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("group %s missing", name)
	return tagGroupJSON{}
}

func createTagValue(t *testing.T, c *client, path, name string) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	if code, body := c.do("POST", path, map[string]string{"name": name}, &v); code != 200 || v.ID == 0 {
		t.Fatalf("value %s: %d %s", name, code, body)
	}
	return v.ID
}

func assertClientTag(t *testing.T, c *client, id, value string) {
	t.Helper()
	var detail struct {
		Tags []struct {
			Value string `json:"value"`
			Group string `json:"group"`
		} `json:"tags"`
	}
	if code, body := c.do("GET", "/api/web/clients/"+id, nil, &detail); code != 200 {
		t.Fatalf("detail: %d %s", code, body)
	}
	if len(detail.Tags) != 1 || detail.Tags[0].Value != value || detail.Tags[0].Group != "地点" {
		t.Fatalf("detail tags: %+v", detail.Tags)
	}
	var list []struct {
		ID   string `json:"client_id"`
		Tags []struct {
			Value string `json:"value"`
		} `json:"tags"`
	}
	if code, body := c.do("GET", "/api/web/clients", nil, &list); code != 200 {
		t.Fatalf("list: %d %s", code, body)
	}
	for _, row := range list {
		if row.ID == id {
			if len(row.Tags) != 1 || row.Tags[0].Value != value {
				t.Fatalf("list tags: %+v", row.Tags)
			}
			return
		}
	}
	t.Fatalf("client %s not in list", id)
}
