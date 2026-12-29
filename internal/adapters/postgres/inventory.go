package postgres

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/fulfillment"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Main is the set of observed merges, not a claim that the provider HEAD is
// still current. A local checkout or a plan cannot contribute to this set.
type MainChange struct {
	beforeReview                        string
	Repository, PR                      int64
	Branch, SHA, Ticket, Status, Reason string
	At                                  time.Time
}
type ReleaseTarget struct {
	Incident                                   bool     `json:",omitempty"`
	Attention                                  []string `json:",omitempty"`
	Product                                    string
	Target                                     fulfillment.Target
	Build, Running, Release, Evidence, Unknown string
	Artifacts                                  []string
	VerifiedAt                                 *time.Time
	Main                                       []MainChange
	Pending                                    int
}
type destination struct {
	product, environment, branch string
	repo                         int64
}
type observation struct {
	priorReview map[string]string
	reviews     map[string]string
	pending     map[string]bool
	ReleaseTarget
	commits, tickets []string
	changed          time.Time
	until            *time.Time
}

// Resolve each repository once across the whole workspace. Filtering by
// project before checking for ambiguous ownership would expose shared merges.
const ExclusiveBindings = `SELECT github_id, (array_agg(project_id))[1] AS project_id, max(revision) AS revision
 FROM active_repository_bindings WHERE workspace_id=$1 GROUP BY github_id HAVING count(DISTINCT project_id)=1`

func (q *Queries) inventory(ctx context.Context, w uuid.UUID, books ledgers) error {
	ids := books.ids()
	if err := q.loadRepositories(ctx, w, books, ids); err != nil {
		return err
	}
	var p uuid.UUID
	rows, err := q.db.Query(ctx, `SELECT d.project_id,d.github_id,d.pr,d.sha,d.data->>'Base',d.merged_at
 FROM project_deliveries d JOIN repository_bindings b ON
 (b.workspace_id,b.project_id,b.revision,b.github_id)=(d.workspace_id,d.project_id,d.binding_revision,d.github_id)
 WHERE d.workspace_id=$1 AND d.project_id=ANY($2) AND d.status='merged' AND d.provider_updated IS NOT NULL
 AND d.merged_at IS NOT NULL AND d.sha<>'' AND d.data->>'Base'=b.canonical_branch
 AND (d.github_id,d.project_id) IN (SELECT github_id,project_id FROM (`+ExclusiveBindings+`) owned)`, w, ids)
	if err != nil {
		return err
	}
	imports := map[uuid.UUID][]MainChange{}
	var m MainChange
	_, err = pgx.ForEachRow(rows, []any{&p, &m.Repository, &m.PR, &m.SHA, &m.Branch, &m.At}, func() error {
		imports[p] = append(imports[p], m)
		return nil
	})
	if err != nil {
		return err
	}
	facts, err := q.db.Query(ctx, `SELECT DISTINCT ON (d.project_id,d.github_id,h.body->'Fact'->>'Environment') d.project_id,d.github_id,h.recorded_at,h.body->'Fact'
 FROM delivery_history h JOIN project_deliveries d USING(workspace_id,project_id,id)
 WHERE h.workspace_id=$1 AND h.project_id=ANY($2) AND h.source='fact' AND h.body->'Fact'->>'Kind'='runtime'
 ORDER BY d.project_id,d.github_id,h.body->'Fact'->>'Environment',h.recorded_at DESC,h.request_id DESC`, w, ids)
	if err != nil {
		return err
	}
	runtime := map[uuid.UUID][]runtimeFact{}
	var f runtimeFact
	_, err = pgx.ForEachRow(facts, []any{&p, &f.Repository, &f.At, &f.Value}, func() error {
		runtime[p] = append(runtime[p], f)
		f = runtimeFact{}
		return nil
	})
	if err != nil {
		return err
	}
	now := time.Now()
	for id, l := range books {
		l.Inventory = l.projectInventory(imports[id], now, runtime[id]...)
	}
	return nil
}

type runtimeFact struct {
	Repository int64
	At         time.Time
	Value      struct{ Environment, Coverage, SHA, Evidence string }
}

func (l DeliveryLedger) projectInventory(imports []MainChange, now time.Time, runtime ...runtimeFact) []ReleaseTarget {
	targets := map[destination]*observation{}
	get := func(product string, t fulfillment.Target) *observation {
		if t.Repository == 0 && l.Repository != nil {
			t.Repository = l.Repository.ID
			t.FullName = l.Repository.FullName
			if t.Branch == "" {
				t.Branch = l.Repository.Target
			}
		}
		k := destination{product, t.Environment, t.Branch, t.Repository}
		if targets[k] == nil {
			targets[k] = &observation{ReleaseTarget: ReleaseTarget{Product: product, Target: t, Unknown: "尚无运行验证"}}
		}
		return targets[k]
	}
	for name, t := range l.Templates {
		if len(t.Sequence()) > 0 {
			get(name, t)
		}
	}
	for _, p := range l.Plans {
		for name, u := range p.Units {
			if len(u.Target.Sequence()) > 0 {
				get(name, u.Target)
			}
		}
	}
	type key struct {
		repo        int64
		sha, ticket string
	}
	changes := map[key]MainChange{}
	linked := map[key]bool{}
	add := func(m MainChange) {
		if m.SHA == "" {
			return
		}
		k := key{m.Repository, m.SHA, m.Ticket}
		if m.Ticket != "" {
			linked[key{m.Repository, m.SHA, ""}] = true
		}
		if _, ok := changes[k]; !ok {
			changes[k] = m
		}
	}
	for _, m := range imports {
		add(m)
	}
	var replay fulfillment.Book
	for _, e := range l.History {
		c := e.Change
		// Membership must be evaluated against the plan as of the receipt.
		if replay.Apply(c, e.Session == nil, e.At) != nil {
			continue
		}
		switch c.Action {
		case "main_commit":
			t := c.Targets[c.Product]
			add(MainChange{Repository: t.Repository, Branch: t.Branch, SHA: c.Version, At: e.At})
		case "verified":
			var v VerifiedDelivery
			if json.Unmarshal([]byte(c.Evidence), &v) != nil {
				continue
			}
			var merges []remote.Merge
			if json.Unmarshal(v.Merges, &merges) != nil || len(merges) == 0 {
				continue
			}
			id := c.Tickets[0]
			last := merges[len(merges)-1]
			m := MainChange{Repository: v.Repository, Branch: v.Target, SHA: v.Result, Ticket: id, PR: last.PR, At: e.At}
			if len(last.Onward) > 0 {
				h := last.Onward[len(last.Onward)-1]
				m.PR, m.SHA, m.Branch = h.PR, h.Result, h.Target
			}
			add(m)
			for name, hops := range last.Additional {
				if len(hops) == 0 {
					continue
				}
				h := hops[len(hops)-1]
				t := replay.Plans[id].Units[name].Target
				add(MainChange{Repository: t.Repository, Branch: h.Target, SHA: h.Result, Ticket: id, PR: h.PR, At: e.At})
			}
		case "request", "decision":
			r := replay.Releases[c.Release]
			if r.Preview == nil {
				continue
			}
			o := get(r.Product, r.Target)
			if o.reviews == nil {
				o.reviews = map[string]string{}
				o.priorReview = map[string]string{}
			}
			for _, sha := range r.Commits {
				if r.Decision == "pending" {
					continue
				}
				if r.Decision != "cancelled" {
					if r.Decision == "approved" {
						o.priorReview[sha] = o.reviews[sha]
					}
					o.reviews[sha] = r.Decision
				}
			}
		case "runner":
			r := replay.Releases[c.Release]
			o := get(r.Product, r.Target)
			stage := "running"
			if r.Digest != "" {
				o.Build = r.Version
				o.Artifacts = []string{r.Digest}
			}
			switch c.Stage {
			case "delivered":
				o.changed = e.At
				o.Running = r.Version
				o.Incident = false
				o.Unknown = ""
				o.Release = c.Release
				o.Evidence = c.Evidence
				o.VerifiedAt = &e.At
				o.until = nil
				if r.Previous == "" {
					o.commits = nil
				}
				o.commits = append(o.commits, r.Commits...)
				o.tickets = append(o.tickets, r.Included...)
				stage = "delivered"
			case "failed", "unknown", "rollback":
				o.Incident = true
				stage = c.Stage
				o.Evidence = c.Evidence
				if stage == "rollback" && r.Previous != "" {
					o.Unknown = ""
					o.Running = r.Previous
					o.VerifiedAt = &e.At
					o.changed = e.At
				}
				if stage == "unknown" {
					o.Unknown = "执行结果未知，请核对运行版本"
				}
			case "activate", "verify":
				o.Unknown = "发布中，等待运行验证"
				if c.Stage == "verify" {
					stage = "verify"
				}
			}
			for _, sha := range r.Commits {
				if stage == "delivered" {
					delete(o.reviews, sha)
				} else {
					o.reviews[sha] = stage
				}
			}
		case "result":
			r := replay.Releases[c.Release]
			o := get(r.Product, r.Target)
			if c.Stage == "passed" && (c.Scope == "build" || len(c.Artifacts) > 0) {
				o.Build = r.Version
				o.Artifacts = slices.Clone(r.Artifacts)
			}
			if c.Stage == "passed" && c.Scope == "verify" {
				o.changed = e.At
				o.Incident = false
				o.Running, o.Release, o.Evidence, o.Unknown = r.Version, c.Release, c.Evidence, ""
				o.VerifiedAt, o.until = &e.At, c.ValidUntil
				o.commits, o.tickets = slices.Clone(c.Commits), slices.Clone(r.Included)
			} else if c.Scope != "build" {
				o.changed = e.At
				o.Incident = c.Stage == "failed" || c.Stage == "unknown"
				o.Unknown = "发布尚未重新验证 " + c.Stage
				o.Evidence = c.Evidence
			}
		case "restore", "rollback", "reverted", "unknown":
			for k, o := range targets {
				if k.product != c.Product || c.Environment != "" && c.Environment != k.environment {
					continue
				}
				o.changed = e.At
				o.Incident = true
				o.Unknown = c.Action + " · " + c.Reason
				o.Evidence = c.Evidence
			}
		}
	}
	for _, f := range runtime {
		if f.Value.Environment == "" || f.Value.Evidence == "" {
			continue
		}
		var dest []*observation
		for k, o := range targets {
			if k.repo == f.Repository && k.environment == f.Value.Environment {
				dest = append(dest, o)
			}
		}
		if len(dest) > 1 {
			continue
		} // legacy evidence has no product key
		if len(dest) == 0 {
			dest = append(dest, get("历史环境", fulfillment.Target{Repository: f.Repository, Environment: f.Value.Environment}))
		}
		o := dest[0]
		if !f.At.After(o.changed) {
			continue
		}
		o.Evidence = f.Value.Evidence
		o.Incident = true
		o.Unknown = "运行核验 " + f.Value.Coverage
		if f.Value.Coverage == "pass" && len(f.Value.SHA) == 40 {
			o.Incident = false
			o.Unknown = ""
			o.Running = f.Value.SHA
			o.VerifiedAt = &f.At
			o.until = nil
			o.Release = ""
			o.commits = []string{f.Value.SHA}
			o.tickets = nil
		}
	}
	for k, m := range changes {
		if linked[k] {
			continue
		}
		matched := false
		p := l.Plans[m.Ticket]
		for d, o := range targets {
			if d.product == "" || d.repo != 0 && m.Repository != d.repo {
				continue
			}
			if u, ok := p.Units[d.product]; ok && len(u.Target.Sequence()) > 0 && u.Target.Environment != d.environment {
				continue
			}
			o.Main = append(o.Main, m)
			matched = true
		}
		if !matched {
			o := get("", fulfillment.Target{Repository: m.Repository, Branch: m.Branch})
			o.Main = append(o.Main, m)
		}
	}
	for _, r := range replay.Releases {
		if r.Preview != nil && r.Decision == "pending" {
			o := get(r.Product, r.Target)
			o.pending = map[string]bool{}
			for _, sha := range r.Commits {
				o.pending[sha] = true
			}
		}
	}
	out := []ReleaseTarget{}
	for _, o := range targets {
		if o.until != nil && !now.Before(*o.until) {
			o.Incident = true
			o.Unknown = "运行验证已过期"
		}
		if o.Unknown != "" {
			o.Running = ""
		}
		for i, m := range o.Main {
			p := l.Plans[m.Ticket]
			u := p.Units[o.Product]
			m.Status = "await_batch"
			switch {
			case o.Running != "" && (slices.Contains(o.commits, m.SHA) || m.Ticket != "" && slices.Contains(o.tickets, m.Ticket) && !m.At.After(*o.VerifiedAt) && u.Stage == "delivered" && u.Release == o.Release):
				m.Status = "delivered"
				m.Reason = o.Evidence
			case p.Exclusion != "" && p.Exclusion == m.SHA:
				m.Status = "exempt"
				m.Reason = p.Reason
			case o.Product == "":
				m.Status = "confirm_target"
				m.Reason = "需确认交付目标"
			case u.Stage == "delivered":
				m.Status = "unknown"
				m.Reason = o.Unknown
				if m.Reason == "" {
					m.Reason = "当前版本缺少包含证据"
				}
			case !u.Since.IsZero() && m.At.After(u.Since) && (u.Stage == "paused" || u.Deferred() || u.Exception != ""):
				m.Status = "await_batch"
			case u.Stage != "":
				m.Status = u.Stage
				m.Reason = u.Reason
				if u.Exception != "" {
					m.Status = u.Exception
				}
				if u.Deferred() && u.Pending() && u.Stage == "waiting" {
					m.Status = "defer"
				}
				if m.Status == "waiting" && u.Next == "verify" {
					m.Status = "verify"
				}
			}
			if state := o.reviews[m.SHA]; state != "" && m.Status != "delivered" {
				m.beforeReview = m.Status
				if previous := o.priorReview[m.SHA]; previous != "" && (state == "approved" || state == "running") {
					m.beforeReview = previous
				}
				m.Status = state
			}
			if o.pending[m.SHA] && m.Status != "delivered" {
				m.beforeReview = m.Status
				m.Status = "pending"
			}
			if m.Status != "delivered" && m.Status != "exempt" && m.Status != "waive" {
				o.Pending++
			}
			o.Main[i] = m
		}
		sort.Slice(o.Main, func(i, j int) bool {
			a, b := o.Main[i], o.Main[j]
			if a.At.Equal(b.At) {
				return a.SHA+a.Ticket < b.SHA+b.Ticket
			}
			return a.At.After(b.At)
		})
		o.Attention = releaseAttention(l.ProjectStage, o.ReleaseTarget)
		out = append(out, o.ReleaseTarget)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Product != b.Product {
			return a.Product < b.Product
		}
		if a.Target.Repository != b.Target.Repository {
			return a.Target.Repository < b.Target.Repository
		}
		if a.Target.Environment != b.Target.Environment {
			return a.Target.Environment < b.Target.Environment
		}
		return a.Target.Branch < b.Target.Branch
	})
	return out
}
