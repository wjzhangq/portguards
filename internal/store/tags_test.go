package store

import (
	"errors"
	"strings"
	"testing"
)

func TestTagSeedAndNames(t *testing.T) {
	s := openTest(t)
	groups, err := s.ListTagGroups(ctx)
	if err != nil || len(groups) != 2 || groups[0].Name != "地点" || groups[1].Name != "负责人" {
		t.Fatalf("seed: %+v %v", groups, err)
	}
	if groups[0].Multi || groups[1].Multi || len(groups[0].Values) != 0 {
		t.Fatalf("seed flags: %+v", groups)
	}
	if _, err := s.CreateTagGroup(ctx, "  ", false); !errors.Is(err, ErrTagName) {
		t.Fatalf("blank: %v", err)
	}
	if _, err := s.CreateTagGroup(ctx, strings.Repeat("a", 65), false); !errors.Is(err, ErrTagName) {
		t.Fatalf("long: %v", err)
	}
	if _, err := s.CreateTagGroup(ctx, "地点", false); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup: %v", err)
	}
	g, err := s.CreateTagGroup(ctx, " 环境 ", true)
	if err != nil || g.Name != "环境" || !g.Multi || g.ID == 0 {
		t.Fatalf("%+v %v", g, err)
	}
}

func TestTagValues(t *testing.T) {
	s := openTest(t)
	loc := groupByName(t, s, "地点")
	bj, err := s.CreateTagValue(ctx, loc.ID, " 北京 ")
	if err != nil || bj.Name != "北京" {
		t.Fatalf("%+v %v", bj, err)
	}
	if _, err := s.CreateTagValue(ctx, loc.ID, "北京"); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup value: %v", err)
	}
	if _, err := s.CreateTagValue(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing group: %v", err)
	}
	if err := s.RenameTagValue(ctx, bj.ID, ""); !errors.Is(err, ErrTagName) {
		t.Fatalf("rename blank: %v", err)
	}
	if err := s.RenameTagValue(ctx, bj.ID, "北京机房"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTagValue(ctx, bj.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTagValue(ctx, bj.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestTagAssignSingleAndMulti(t *testing.T) {
	s := openTest(t)
	loc := groupByName(t, s, "地点")
	bj := mustValue(t, s, loc.ID, "北京")
	sh := mustValue(t, s, loc.ID, "上海")
	c := mustClient(t, s, "10.1.0.1")
	if err := s.SetClientTags(ctx, c.ID, []int64{bj.ID, sh.ID}); !errors.Is(err, ErrTagSingle) {
		t.Fatalf("two locations: %v", err)
	}
	if err := s.SetClientTags(ctx, c.ID, []int64{bj.ID, bj.ID}); err != nil {
		t.Fatal(err)
	}
	tags := mustClientTags(t, s)
	if len(tags[c.ID]) != 1 || tags[c.ID][0].Value != "北京" || tags[c.ID][0].Group != "地点" || tags[c.ID][0].Multi {
		t.Fatalf("assigned: %+v", tags[c.ID])
	}
	assertValueCount(t, s, "地点", "北京", 1)
	assertValueCount(t, s, "地点", "上海", 0)
	if err := s.SetClientTags(ctx, "missing", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing client: %v", err)
	}
	if err := s.SetClientTags(ctx, c.ID, []int64{999}); !errors.Is(err, ErrTagValue) {
		t.Fatalf("unknown value: %v", err)
	}
}

func TestTagMultiSwitchAndCascade(t *testing.T) {
	s := openTest(t)
	g, err := s.CreateTagGroup(ctx, "环境", true)
	if err != nil {
		t.Fatal(err)
	}
	a := mustValue(t, s, g.ID, "prod")
	b := mustValue(t, s, g.ID, "test")
	c := mustClient(t, s, "10.1.0.2")
	if err := s.SetClientTags(ctx, c.ID, []int64{a.ID, b.ID}); err != nil {
		t.Fatal(err)
	}
	off := false
	if err := s.UpdateTagGroup(ctx, g.ID, nil, &off); !errors.Is(err, ErrTagMulti) {
		t.Fatalf("disable multi: %v", err)
	}
	if err := s.SetClientTags(ctx, c.ID, []int64{a.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTagGroup(ctx, g.ID, nil, &off); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if tags := mustClientTags(t, s); len(tags[c.ID]) != 0 {
		t.Fatalf("cascade: %+v", tags)
	}
	if err := s.DeleteTagGroup(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTagGroup(ctx, g.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete group twice: %v", err)
	}
}

func groupByName(t *testing.T, s *Store, name string) TagGroup {
	t.Helper()
	groups, err := s.ListTagGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g.Name == name {
			return g
		}
	}
	t.Fatalf("group %s not found", name)
	return TagGroup{}
}

func mustValue(t *testing.T, s *Store, groupID int64, name string) TagValue {
	t.Helper()
	v, err := s.CreateTagValue(ctx, groupID, name)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mustClient(t *testing.T, s *Store, ip string) *Client {
	t.Helper()
	c := &Client{ClientIP: ip, Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	return c
}

func mustClientTags(t *testing.T, s *Store) map[string][]ClientTag {
	t.Helper()
	tags, err := s.ListClientTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

func assertValueCount(t *testing.T, s *Store, group, value string, want int) {
	t.Helper()
	g := groupByName(t, s, group)
	for _, v := range g.Values {
		if v.Name == value && v.Count == want {
			return
		}
	}
	t.Fatalf("%s/%s count want %d in %+v", group, value, want, g.Values)
}
