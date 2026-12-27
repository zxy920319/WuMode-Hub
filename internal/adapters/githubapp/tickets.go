package githubapp

import (
	"context"
	"crypto"
	"fmt"
	"net/url"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

const TicketContext = "wumode/ticket-v1"

func (p Pull) TicketCandidate(src PRSource, target string) bool {
	return p.Validate(src) == nil && p.ID > 0 && !p.Draft && p.Base.Ref == target && p.Head.Repo.ID == src.Remote.ID && strings.EqualFold(p.Head.Repo.FullName, src.Remote.FullName) && validSHA(p.Head.SHA) && (p.State == "open" || p.Merged)
}

// Always include unchanged open PRs: they may share a SHA with an updated PR.
func (a *App) OpenPulls(ctx context.Context, r repository.Remote, target string) ([]Pull, error) {
	if !r.Valid() || !repository.ValidBranch(target) {
		return nil, ErrInvalid
	}
	var pulls []Pull
	for page := 1; page <= 100; page++ {
		var batch []Pull
		path := fmt.Sprintf("repos/%s/pulls?state=open&base=%s&per_page=100&page=%d", r.FullName, url.QueryEscape(target), page)
		var err error
		if a.Selected(r.ID) {
			err = a.get(ctx, r.ID, path, &batch)
		} else {
			err = public(ctx, path, &batch)
		}
		if err != nil {
			return nil, err
		}
		if batch == nil {
			return nil, ErrInvalid
		}
		for _, pr := range batch {
			if pr.Number < 1 || pr.ID <= 0 || pr.Validate(PRSource{r, pr.Number}) != nil || pr.State != "open" || pr.Base.Ref != target || !validSHA(pr.Head.SHA) {
				return nil, ErrInvalid
			}
		}
		pulls = append(pulls, batch...)
		if len(batch) < 100 {
			return pulls, nil
		}
	}
	return nil, ErrLimited
}

// Not constructed by Core until a dedicated App is approved for the exact target.
type TicketWriter struct {
	app    *App
	remote repository.Remote
	appID  int64
}

func NewTicketWriter(client string, installation, appID int64, key crypto.Signer, r repository.Remote) (*TicketWriter, error) {
	if appID <= 0 || !r.Valid() {
		return nil, ErrDenied
	}
	a, err := New(client, installation, key, []int64{r.ID})
	if err != nil {
		return nil, err
	}
	return &TicketWriter{a, r, appID}, nil
}

func (w *TicketWriter) Publish(ctx context.Context, r repository.Remote, head, state string) error {
	if w == nil || w.app == nil || r != w.remote || !validSHA(head) || state != "success" && state != "failure" {
		return ErrDenied
	}
	jwt, err := w.app.jwt()
	if err != nil {
		return err
	}
	client, err := w.app.client(jwt)
	if err != nil {
		return ErrInvalid
	}
	req, err := client.NewRequest(ctx, "GET", "app", nil)
	if err != nil {
		return ErrInvalid
	}
	var identity struct{ ID int64 }
	res, err := client.Do(req, &identity)
	if err = classify(res, err); err != nil {
		return err
	}
	if identity.ID != w.appID {
		return ErrDenied
	}
	token, err := w.app.exchange(ctx, r.ID, jwt, map[string]string{"metadata": "read", "statuses": "write"})
	if err != nil {
		return err
	}
	client, err = w.app.client(token.raw)
	if err != nil {
		return ErrInvalid
	}
	desc := "Link a ticket in WuMode and recheck"
	if state == "success" {
		desc = "Ticket association verified"
	}
	req, err = client.NewRequest(ctx, "POST", fmt.Sprintf("repos/%s/statuses/%s", r.FullName, head), map[string]string{"state": state, "context": TicketContext, "description": desc})
	if err != nil {
		return ErrInvalid
	}
	var receipt struct {
		Context, State string
		ID             int64
	}
	res, err = client.Do(req, &receipt)
	if err = classify(res, err); err != nil {
		return err
	}
	if receipt.ID <= 0 || receipt.Context != TicketContext || receipt.State != state {
		return ErrInvalid
	}
	return nil
}
