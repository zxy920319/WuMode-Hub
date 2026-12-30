package githubapp

import (
	"context"
	"errors"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// One instance per Hub. The anonymous quota is shared by the egress IP,
// installation quota by all selected repositories. Proofs are narrower.
type MilestoneQuota struct {
	mu     sync.Mutex
	until  map[int64]time.Time
	graphs map[proofScope]*proofGraph
	now    func() time.Time
}

type proofScope struct {
	project      string
	revision     uint64
	remote       repository.Remote
	installation int64
}

type proofGraph struct {
	mu sync.RWMutex
	// Only exact, verified commit parents and successful ancestor comparisons.
	parents   map[string][2]string
	ancestors map[string][]string
	edges     int
}

type MilestoneCheck struct {
	quota    *MilestoneQuota
	scope    proofScope
	graph    *proofGraph
	reader   repoReader
	Auth     string
	Requests map[string]int
	Hits     int
	Endpoint string
}

func (q *MilestoneQuota) clock() time.Time {
	if q.now != nil {
		return q.now()
	}
	return time.Now()
}

// Begin always verifies current provider access and repository identity before
// consulting the graph. A selected App never retries anonymously on denial.
func (q *MilestoneQuota) Begin(ctx context.Context, a *App, project string, revision uint64, r repository.Remote) (*MilestoneCheck, error) {
	c := &MilestoneCheck{quota: q, scope: proofScope{project: project, revision: revision, remote: r}, Auth: "public_no_app", Requests: map[string]int{}}
	if a.Selected(r.ID) {
		c.scope.installation = a.installation
		c.Auth = "installation"
	} else if a != nil {
		c.Auth = "public_unselected"
	}
	if !r.Valid() || project == "" || revision == 0 {
		return c, ErrInvalid
	}
	c.reader = repoReader{ctx: ctx, app: a, remote: r, check: c}
	var identity struct {
		ID   int64
		Name string `json:"full_name"`
	}
	if err := c.reader.get("repository", "", &identity); err != nil {
		return c, err
	}
	if identity.ID != r.ID || identity.Name != r.FullName {
		return c, ErrInvalid
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.graphs[c.scope] == nil {
		if q.graphs == nil || len(q.graphs) >= 64 {
			q.graphs = make(map[proofScope]*proofGraph)
		}
		q.graphs[c.scope] = &proofGraph{parents: map[string][2]string{}, ancestors: map[string][]string{}}
	}
	c.graph = q.graphs[c.scope]
	return c, nil
}

func (c *MilestoneCheck) before(endpoint string) error {
	q := c.quota
	q.mu.Lock()
	defer q.mu.Unlock()
	c.Endpoint = endpoint
	if left := q.until[c.scope.installation].Sub(q.clock()); left > 0 {
		return RateLimit{Seconds: int64(math.Ceil(left.Seconds()))}
	}
	c.Requests[endpoint]++
	return nil
}

func (c *MilestoneCheck) failed(err error) error {
	q := c.quota
	q.mu.Lock()
	defer q.mu.Unlock()
	if errors.Is(err, ErrDenied) {
		delete(q.graphs, c.scope)
	}
	if !errors.Is(err, ErrLimited) {
		return err
	}
	var limit RateLimit
	if !errors.As(err, &limit) {
		limit.Seconds = 60
	}
	if q.until == nil {
		q.until = map[int64]time.Time{}
	}
	bucket := c.scope.installation
	now := q.clock()
	until := now.Add(time.Duration(limit.Seconds) * time.Second)
	if until.After(q.until[bucket]) {
		q.until[bucket] = until
	}
	return RateLimit{Seconds: int64(math.Ceil(q.until[bucket].Sub(now).Seconds()))}
}

func (g *proofGraph) remember(tip, first, second string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	// Eviction can only cause a new provider read.
	if g.edges >= 2048 {
		g.parents = map[string][2]string{}
		g.ancestors = map[string][]string{}
		g.edges = 0
	}
	if second != "" {
		g.parents[tip] = [2]string{first, second}
	} else {
		g.ancestors[tip] = append(g.ancestors[tip], first)
	}
	g.edges++
}

// Walk from descendants to proven ancestors. A missing edge is unknown.
func (g *proofGraph) walk(tips ...string) map[string]bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	seen := map[string]bool{}
	var visit func(string)
	visit = func(sha string) {
		if seen[sha] {
			return
		}
		seen[sha] = true
		if pair, ok := g.parents[sha]; ok {
			visit(pair[0])
			visit(pair[1])
		}
		for _, ancestor := range g.ancestors[sha] {
			visit(ancestor)
		}
	}
	// Exclude the roots themselves unless they are another tip's ancestor.
	for _, tip := range tips {
		if pair, ok := g.parents[tip]; ok {
			visit(pair[0])
			visit(pair[1])
		}
		for _, ancestor := range g.ancestors[tip] {
			visit(ancestor)
		}
	}
	return seen
}

func (c *MilestoneCheck) Ancestor(base, head string) error {
	return c.reader.ancestor(base, head)
}

func (c *MilestoneCheck) BranchHead(branch string) (string, error) {
	return c.reader.branchHead(branch)
}

// Check the newest contributions first. Earlier merges on the same chain
// become reachable after a single comparison to the candidate.
func (c *MilestoneCheck) Contributions(base, head string, contributions map[string]string) (string, error) {
	if !validSHA(base) || !validSHA(head) {
		return "", ErrInvalid
	}
	keys := map[string]string{base: ""}
	for key, sha := range contributions {
		if !validSHA(sha) {
			return key, ErrInvalid
		}
		if old, ok := keys[sha]; !ok || key < old {
			keys[sha] = key
		}
	}
	tips := make([]string, 0, len(keys))
	for sha := range keys {
		tips = append(tips, sha)
	}
	sort.Strings(tips)
	// One traversal finds contributions covered by other contributions.
	// Recheck reachability from head before skipping anything, even if a
	// concurrent cache eviction removed an edge between the two passes.
	older := c.graph.walk(tips...)
	for _, sha := range tips {
		if !older[sha] {
			if err := c.Ancestor(sha, head); err != nil {
				return keys[sha], err
			}
		}
	}
	covered := c.graph.walk(head)
	for _, sha := range tips {
		if !older[sha] {
			continue
		}
		if covered[sha] {
			c.Hits++
			continue
		}
		if err := c.Ancestor(sha, head); err != nil {
			return keys[sha], err
		}
	}
	return "", nil
}
