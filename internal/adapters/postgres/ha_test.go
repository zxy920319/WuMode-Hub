package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHASender(t *testing.T) {
	for _, channel := range []string{"notify/mobile_app_fixture", persistentService} {
		var first string
		calls := 0
		code := 200
		service := func(_ context.Context, path string, body []byte) (int, error) {
			calls++
			if path != channel || !json.Valid(body) || strings.Contains(string(body), "internal-key") {
				t.Fatal("payload")
			}
			var p struct {
				NotificationID string `json:"notification_id"`
				Data           struct{ Tag string }
			}
			if err := json.Unmarshal(body, &p); err != nil {
				t.Fatal(err)
			}
			tag := p.Data.Tag
			if channel == persistentService {
				tag = p.NotificationID
			}
			if !strings.HasPrefix(tag, "wumode_") || first != "" && first != tag {
				t.Fatal("unstable key")
			}
			first = tag
			if code == 0 {
				return 0, errors.New("sensitive provider message")
			}
			return code, nil
		}
		send, err := HASender(service, channel, func(context.Context, Reminder) (HAMessage, error) { return HAMessage{"test", "hello"}, nil })
		if err != nil {
			t.Fatal(err)
		}
		for status, want := range map[int]Outcome{200: Delivered, 401: PermanentFailure, 400: PermanentFailure, 429: Unknown, 500: Unknown, 0: Unknown} {
			code = status
			before := calls
			result, receipt := send(t.Context(), "internal-key", Reminder{Channel: channel})
			if result != want || receipt == "" || strings.Contains(receipt, "sensitive") || calls != before+1 {
				t.Fatal(result, receipt)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if result, _ := send(ctx, "x", Reminder{Channel: channel}); result != RetryableFailure || calls != 6 {
			t.Fatal("not sent")
		}
		if result, _ := send(t.Context(), "x", Reminder{Channel: "other"}); result != PermanentFailure || calls != 6 {
			t.Fatal("wrong channel")
		}
	}
	if _, err := HAClient("http://example.test", "token"); err == nil {
		t.Fatal("plaintext")
	}
	if _, err := HAClient("https://example.test/path", "token"); err == nil {
		t.Fatal("path")
	}
	client, err := HAClient("https://example.test", "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client(t.Context(), "script/other", nil); err == nil {
		t.Fatal("wrong service")
	}

}

type haFixture func(*http.Request) (*http.Response, error)

func (f haFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestHAHTTP(t *testing.T) {
	for _, body := range []string{"[]", "null", "untrusted"} {
		calls := 0
		service := haHTTP("https://example.test", "fixture", haFixture(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "POST" || r.URL.Path != "/api/services/persistent_notification/create" || r.Header.Get("Authorization") != "Bearer fixture" {
				t.Fatal("request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}))
		code, err := service(t.Context(), persistentService, nil)
		if (code == 200 && err == nil) != (body == "[]") || calls != 1 {
			t.Fatal("acceptance")
		}
	}
}
