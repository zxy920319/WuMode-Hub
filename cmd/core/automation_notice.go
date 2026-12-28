package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

// Named, opt-in local adapters. No remote URL, proxy, redirects, cookies
// or credentials from the triggering request can reach the receiver.
type noticeTarget struct {
	Project           uuid.UUID
	Channel, Endpoint string
}

func configuredNotice() noticeTarget {
	var target noticeTarget
	if a.Strict([]byte(compat.Getenv("WUMODE_AUTOMATION_RECEIVER")), &target) != nil {
		return noticeTarget{}
	}
	return target
}
func (n noticeTarget) Allows(project uuid.UUID, channel string) bool {
	u, err := url.Parse(n.Endpoint)
	return err == nil && project != uuid.Nil && n.Project == project && n.Channel == channel && channel != "" && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}
func (n noticeTarget) Exchange(ctx context.Context, notice a.Notice, send bool) (string, string) {
	method := http.MethodGet
	var data []byte
	if send {
		method = http.MethodPost
		data, _ = json.Marshal(struct {
			Key     uuid.UUID `json:"key"`
			Summary a.Counts  `json:"summary"`
			Items   []a.Fact  `json:"items"`
		}{notice.Key, notice.Summary, notice.Items})
	}
	req, err := http.NewRequestWithContext(ctx, method, n.Endpoint+"/"+notice.Key.String(), bytes.NewReader(data))
	if err != nil {
		return "uncertain", ""
	}
	req.Header.Set("Idempotency-Key", notice.Key.String())
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "uncertain", ""
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	var ack struct {
		Key     uuid.UUID `json:"key"`
		State   string    `json:"state"`
		Receipt uuid.UUID `json:"receipt"`
	}
	if err != nil || len(raw) > 4096 || res.StatusCode < 200 || res.StatusCode >= 300 || a.Strict(raw, &ack) != nil || ack.Key != notice.Key || ack.Receipt == uuid.Nil || ack.State != "accepted" && ack.State != "confirmed" {
		return "uncertain", ""
	}
	return ack.State, ack.Receipt.String()
}
