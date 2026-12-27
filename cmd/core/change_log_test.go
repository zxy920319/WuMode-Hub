package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
	"time"
)

func TestChangeLog(t *testing.T) {
	now := time.Now()
	id := uuid.New()
	c := changeRow{ID: uuid.New(), Repo: 4242, Number: 17, Merged: &now, URL: "https://github.com/example/demo/pull/17", Status: "merged", SHA: strings.Repeat("a", 40), Data: changeData{Base: "main", Title: "feat(app): 更新查询", Body: "## 关联工作\nDEMO-1 DEMO-2 FOREIGN-9\n## 验证与交付\nprivate-secret\n## 这次改变了什么\narchive_only"}}
	c.Data.Sections = prSections(c.Data.Body)
	c.Facts = []factRevision{{ID: uuid.New(), Fact: changeFact{Kind: "link", Ticket: id, Subject: "DEMO-1"}}}
	tickets := map[string]string{"DEMO-1": id.String(), "DEMO-2": uuid.NewString()}
	item, ok := indexChange(c, tickets)
	raw, _ := json.Marshal(item)
	if !ok || len(item.Mentioned) != 2 || len(item.Linked) != 1 || len(item.AuthorSections) != 3 || strings.Contains(string(raw), "private-secret") || item.Merge.Summary != "更新查询。" {
		t.Fatal("claim separation")
	}
	c.Facts = append(c.Facts, factRevision{Fact: changeFact{Kind: "unlink", Ticket: id}})
	c.Data.Title = "secret: api_key=foo"
	item, ok = indexChange(c, tickets)
	if !ok || len(item.Linked) != 0 || item.Archive != "review" || item.Merge.Summary != "" {
		t.Fatal("redaction or correction")
	}
	c.Status = "closed"
	if _, ok = indexChange(c, tickets); ok {
		t.Fatal("closed only")
	}
}
