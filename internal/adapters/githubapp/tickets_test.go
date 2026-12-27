package githubapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

func TestIsolatedTicketWriter(t *testing.T) {
	read, _, _ := fake(t, nil)
	repo := repository.Remote{ID: 42, FullName: "team/demo"}
	writer, err := NewTicketWriter("fixture", 321, 77, read.signer, repo)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("a", 40)
	appID, writes := 77, 0
	extra := ""
	writer.app.transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/app":
			return reply(200, fmt.Sprintf(`{"id":%d}`, appID)), nil
		case "/app/installations/321/access_tokens":
			var body struct {
				IDs         []int `json:"repository_ids"`
				Permissions map[string]string
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.IDs) != 1 || body.IDs[0] != 42 || len(body.Permissions) != 2 || body.Permissions["statuses"] != "write" || body.Permissions["metadata"] != "read" {
				t.Fatal("scope")
			}
			return reply(201, fmt.Sprintf(`{"token":"fixture","expires_at":%q,"permissions":{"statuses":"write","metadata":"read"%s},"repositories":[{"id":42}]}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339), extra)), nil
		case "/repos/team/demo/statuses/" + head:
			var body map[string]string
			if req.Method != "POST" || json.NewDecoder(req.Body).Decode(&body) != nil || len(body) != 3 || body["context"] != TicketContext || body["state"] != "failure" || body["description"] != "Link a ticket in WuMode and recheck" {
				t.Fatal("external fields")
			}
			writes++
			return reply(201, `{"id":42,"context":"wumode/ticket-v1","state":"failure"}`), nil
		}
		t.Fatal(req.URL.Path)
		return nil, ErrDenied
	})
	if err := writer.Publish(t.Context(), repo, head, "failure"); err != nil {
		t.Fatal(err)
	}
	extra = `,"contents":"write"`
	if err := writer.Publish(t.Context(), repo, head, "success"); err != ErrDenied {
		t.Fatal(err)
	}
	extra = ""
	appID = 78
	if err := writer.Publish(t.Context(), repo, head, "success"); err != ErrDenied {
		t.Fatal(err)
	}
	if writes != 1 || len(read.tokens) != 0 || len(writer.app.tokens) != 0 {
		t.Fatal("unexpected publication or token reuse")
	}
}
