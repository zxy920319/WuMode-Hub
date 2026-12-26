package postgres

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/activity"
)

// HomeReader has no caller-supplied entity, service or origin.
type HomeReader func(context.Context) HomeHealth

type HomeHealth struct {
	Service string       `json:"service"`
	AsOf    *time.Time   `json:"as_of,omitempty"`
	Devices []HomeDevice `json:"devices,omitempty"`
}

type HomeDevice struct {
	ID         string     `json:"id"`
	State      string     `json:"state"`
	Collection string     `json:"collection"`
	SampleAt   *time.Time `json:"sample_at,omitempty"`
	CPU        *float64   `json:"cpu_percent,omitempty"`
}

func NewHomeReader(origin, file string) HomeReader {
	if origin == "" && file == "" {
		return func(context.Context) HomeHealth { return HomeHealth{Service: "disabled"} }
	}
	raw, err := os.ReadFile(file)
	token := strings.TrimSpace(string(raw))
	if err != nil || !validHAConfig(origin, token) {
		return func(context.Context) HomeHealth { return HomeHealth{Service: "configuration_error"} }
	}
	return homeReader(origin, token, http.DefaultTransport)
}

type haReading struct {
	state  string
	status int
}

func homeReader(origin, token string, transport http.RoundTripper) HomeReader {
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	read := func(ctx context.Context, id string) haReading {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/states/"+id, nil)
		if err != nil {
			return haReading{}
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(req)
		if err != nil {
			return haReading{}
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return haReading{status: res.StatusCode}
		}
		var data struct {
			Entity string `json:"entity_id"`
			State  string `json:"state"`
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if err != nil || json.Unmarshal(body, &data) != nil || data.Entity != id || data.State == "" {
			return haReading{}
		}
		return haReading{state: data.State, status: http.StatusOK}
	}
	return func(ctx context.Context) HomeHealth {
		ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		hosts := [...]string{"rp4", "pc", "rp5"}
		var values [len(hosts)][3]haReading
		var wg sync.WaitGroup
		for i, node := range hosts {
			prefix := "rp4_host_" + node
			for j, id := range []string{"binary_sensor." + prefix + "_online", "sensor." + prefix + "_sample_time", "sensor." + prefix + "_cpu_percent"} {
				wg.Go(func() { values[i][j] = read(ctx, id) })
			}
		}
		wg.Wait()
		count := 0
		for _, row := range values {
			for _, v := range row {
				switch v.status {
				case http.StatusForbidden, http.StatusUnauthorized:
					return HomeHealth{Service: "denied"}
				case http.StatusOK:
					count++
				}
			}
		}
		if count == 0 {
			return HomeHealth{Service: "unreachable"}
		}
		out := HomeHealth{Service: "up"}
		if count < len(values)*len(values[0]) {
			out.Service = "partial"
		}
		now := time.Now()
		out.AsOf = &now
		for i, node := range hosts {
			row := values[i]
			out.Devices = append(out.Devices, homeDevice(node, row[0].state, row[1].state, row[2].state, now))
		}
		return out
	}
}

// Home publishes every 15s. Its online flag is a collector heartbeat, not
// a power sensor. HA last_changed on a stable value is not a sample clock.
func homeDevice(id, online, sample, cpu string, now time.Time) HomeDevice {
	d := HomeDevice{ID: id, State: "unknown", Collection: "unknown"}
	if online == "off" {
		d.Collection = "disconnected"
	}
	at, err := time.Parse(time.RFC3339Nano, sample)
	if err != nil || at.After(now) {
		return d
	}
	d.SampleAt = &at
	h := activity.Health{State: "up", ObservedAt: at, TTL: 75}
	if h.At(now) == "unknown" {
		d.Collection = "stale"
		return d
	}
	if online != "on" {
		return d
	}
	d.State = "up"
	d.Collection = "partial"
	if v, err := strconv.ParseFloat(cpu, 64); err == nil && !math.IsNaN(v) && v >= 0 && v <= 100 {
		d.CPU = &v
		d.Collection = "fresh"
	}
	return d
}
