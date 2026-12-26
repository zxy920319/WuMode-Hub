package postgres

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHomeDevice(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		online                 string
		age                    int
		cpu, state, collection string
	}{
		{"on", 74, "0", "up", "fresh"},
		{"on", 75, "40", "unknown", "stale"},
		{"on", -1, "40", "unknown", "unknown"},
		{"off", 5, "40", "unknown", "disconnected"},
		{"unavailable", 5, "40", "unknown", "unknown"},
		{"on", 5, "NaN", "up", "partial"},
		{"on", 5, "101", "up", "partial"},
	} {
		d := homeDevice("pc", tc.online, now.Add(-time.Duration(tc.age)*time.Second).Format(time.RFC3339Nano), tc.cpu, now)
		if d.State != tc.state || d.Collection != tc.collection || (d.CPU != nil) != (tc.collection == "fresh") {
			t.Fatalf("%+v => %+v", tc, d)
		}
	}
}
func TestHomeReader(t *testing.T) {
	if NewHomeReader("", "")(t.Context()).Service != "disabled" || NewHomeReader("http://example.test", "")(t.Context()).Service != "configuration_error" {
		t.Fatal("configuration")
	}
	const root = "https://ha.example/api/states/"
	entities := map[string]string{}
	for _, host := range []string{"rp4", "pc", "rp5"} {
		entities["binary_sensor.rp4_host_"+host+"_online"] = "on"
		entities["sensor.rp4_host_"+host+"_sample_time"] = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
		entities["sensor.rp4_host_"+host+"_cpu_percent"] = "13.5"
	}
	status := 200
	read := homeReader("https://ha.example", "private", haFixture(func(r *http.Request) (*http.Response, error) {
		id := strings.TrimPrefix(r.URL.String(), root)
		state, ok := entities[id]
		if !ok || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private" {
			t.Error("unexpected request")
			return nil, ErrHAUnavailable
		}
		if status == 0 {
			return nil, ErrHAUnavailable
		}
		code := status
		if code != 302 && id != "sensor.rp4_host_pc_cpu_percent" {
			code = 200
		}
		if code == 400 {
			id = "wrong"
			code = 200
		}
		body, _ := json.Marshal(map[string]string{"entity_id": id, "state": state, "attributes": "private"})
		return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://elsewhere.example/"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	}))
	for _, tc := range []struct {
		code    int
		service string
	}{
		{200, "up"}, {403, "denied"}, {400, "partial"}, {404, "partial"}, {302, "unreachable"}, {0, "unreachable"}, {200, "up"},
	} {
		status = tc.code
		h := read(t.Context())
		data, err := json.Marshal(h)
		if err != nil || h.Service != tc.service || strings.Contains(string(data), "private") || strings.Contains(string(data), "rp4_host_") {
			t.Fatalf("%d: %s", status, data)
		}
		switch h.Service {
		case "up", "partial":
			if len(h.Devices) != 3 || h.Devices[2].ID != "rp5" || h.Devices[2].Collection != "fresh" || h.Devices[0].ID != "rp4" || h.Devices[1].ID != "pc" || h.Devices[0].CPU == nil || *h.Devices[0].CPU != 13.5 || (h.Devices[1].CPU != nil) != (h.Service == "up") {
				t.Fatal(string(data))
			}
		default:
			if len(h.Devices) != 0 {
				t.Fatal("leaked previous sample")
			}
		}
	}
}
