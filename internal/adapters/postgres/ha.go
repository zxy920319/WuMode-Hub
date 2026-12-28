package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// HAService uses the existing Home Assistant API. It returns the HTTP
// status only. A timeout after dispatch is indistinguishable from delivery.
type HAService func(context.Context, string, []byte) (int, error)

func HAClient(origin, token string) (HAService, error) {
	if !validHAConfig(origin, token) {
		return nil, ErrInvalidCommand
	}
	return haHTTP(origin, token, http.DefaultTransport), nil
}

func validHAConfig(origin, token string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host || token == "" || strings.ContainsAny(token, " \r\n\t") ||
		(u.Scheme != "https" && origin != "http://127.0.0.1:8123") {
		return false
	}
	return true
}
func haHTTP(origin, token string, transport http.RoundTripper) HAService {
	client := http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, path string, body []byte) (int, error) {
		if !mobileService.MatchString(path) && path != persistentService {
			return 0, ErrInvalidCommand
		}
		req, err := http.NewRequestWithContext(ctx, "POST", origin+"/api/services/"+path, bytes.NewReader(body))
		if err != nil {
			return 0, ErrInvalidCommand
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return 0, ErrHAUnavailable
		}
		defer res.Body.Close()
		if res.StatusCode == 200 {
			payload, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
			var states []json.RawMessage
			if err != nil || json.Unmarshal(payload, &states) != nil || states == nil {
				return 0, ErrHAUnavailable
			}
		}
		return res.StatusCode, nil
	}
}

const persistentService = "persistent_notification/create"

var mobileService = regexp.MustCompile("^notify/mobile_app_[a-z0-9_]+$")
var ErrHAUnavailable = fmt.Errorf("HA_RESPONSE_UNKNOWN")

type HAMessage struct{ Title, Message string }
type HARender func(context.Context, Reminder) (HAMessage, error)

// HASender pins one channel per sender. Do not mark the provider idempotent.
// A tag or notification_id is a replacement hint, not a delivery guarantee.
func HASender(service HAService, channel string, render HARender) (ReminderSender, error) {
	if service == nil || render == nil || !mobileService.MatchString(channel) && channel != persistentService {
		return nil, ErrInvalidCommand
	}
	return func(ctx context.Context, key string, r Reminder) (Outcome, string) {
		if key == "" || r.Channel != channel {
			return PermanentFailure, "ha_invalid_target"
		}
		m, err := render(ctx, r)
		if err != nil || strings.TrimSpace(m.Message) == "" {
			return PermanentFailure, "ha_invalid_message"
		}
		id := fmt.Sprintf("witchup_%x", sha256.Sum256([]byte(key)))
		payload := map[string]any{"title": m.Title, "message": m.Message}
		if channel == persistentService {
			payload["notification_id"] = id
		} else {
			payload["data"] = map[string]any{"tag": id, "ttl": 300}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return PermanentFailure, "ha_invalid_message"
		}
		if ctx.Err() != nil {
			return RetryableFailure, "ha_unsent"
		}
		status, err := service(ctx, channel, body)
		if err != nil {
			return Unknown, "ha_unknown:" + id
		}
		switch status {
		case 200:
			return Delivered, "ha_accepted:" + id
		case 400, 401, 403, 404, 405, 422:
			return PermanentFailure, fmt.Sprintf("ha_rejected_%d", status)
		default:
			return Unknown, "ha_unknown:" + id
		}
	}, nil
}
