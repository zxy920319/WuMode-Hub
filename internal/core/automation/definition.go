package automation

import (
	"fmt"
	"github.com/google/uuid"
	"regexp"
	"strings"
)

// Recipe contains only the operations supported by the first caller adapter.
// References point backward and are checked against the producer's output type.
type Recipe struct {
	Exclusive    string             `json:"exclusive_group,omitempty"`
	Title        string             `json:"title"`
	Protocol     int                `json:"protocol_version"`
	Trigger      string             `json:"trigger"`
	DefaultLabel string             `json:"default_label,omitempty"`
	Projects     map[string]Mapping `json:"projects"`
	Steps        []Operation        `json:"steps"`
}

type Mapping struct {
	Channel     string   `json:"channel,omitempty"`
	Mode        string   `json:"mode,omitempty"`
	MaxChildren int      `json:"max_children,omitempty"`
	OnLabel     string   `json:"on_label,omitempty"`
	OnCreate    bool     `json:"on_create,omitempty"`
	Label       string   `json:"label,omitempty"`
	InvokeLabel string   `json:"invoke_label,omitempty"`
	Choices     []string `json:"choices,omitempty"`
}

type Operation struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Input  string    `json:"input,omitempty"`
	When   string    `json:"when,omitempty"`
	Prompt uuid.UUID `json:"waza,omitempty"`
	Combo  uuid.UUID `json:"combo,omitempty"`
}

type Prompt struct {
	ID      uuid.UUID `json:"id"`
	Version int64     `json:"version"`
	Body    string    `json:"body"`
}

type Source struct {
	ComboVersion int64    `json:"combo_version,omitempty"`
	Prompts      []Prompt `json:"prompts"`
}

type Snapshot struct {
	Recipe
	Sources map[string]Source `json:"sources"`
}

type Parameters struct {
	Label  string `json:"label"`
	Source string `json:"source"`
}

var stepName = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")

func (r Recipe) Validate() error {
	if r.Protocol != Protocol || r.Trigger != "invoke" || strings.TrimSpace(r.Title) == "" || len(r.Title) > 512 || len(r.Steps) == 0 || len(r.Steps) > 32 || len(r.Projects) == 0 || len(r.Projects) > 100 {
		return fmt.Errorf("invalid definition or protocol")
	}
	if r.Exclusive != "" && !stepName.MatchString(r.Exclusive) {
		return fmt.Errorf("invalid exclusive group")
	}
	if r.Planning() {
		want := []string{"load", "analyze", "lookup", "plan", "create", "label", "summary", "notify"}
		for i, s := range r.Steps {
			if s.Kind != want[i] || i > 0 && s.Input != r.Steps[i-1].ID || s.When != "" {
				return fmt.Errorf("invalid planning step %s", s.ID)
			}
		}
	}
	kinds := map[string]string{}
	for i, s := range r.Steps {
		if !stepName.MatchString(s.ID) || kinds[s.ID] != "" {
			return fmt.Errorf("invalid step id %q", s.ID)
		}
		ok := false
		switch s.Kind {
		case "load":
			ok = i == 0 && s.Input == "" && s.When == ""
		case "analyze":
			ok = kinds[s.Input] == "load" && s.When == "" && (s.Prompt != uuid.Nil) != (s.Combo != uuid.Nil)
		case "lookup":
			ok = i == 2 && r.Planning() && kinds[s.Input] == "analyze" && s.When == ""
		case "plan":
			ok = i == 3 && r.Planning() && kinds[s.Input] == "lookup" && s.When == "" && (s.Prompt != uuid.Nil) != (s.Combo != uuid.Nil)
		case "summary":
			ok = r.Notifies() && i == 6 && (s.Prompt != uuid.Nil) != (s.Combo != uuid.Nil)
		case "notify":
			ok = r.Notifies() && i == 7
		case "create":
			ok = r.Creates() && i == 4
		case "label":
			ok = r.Creates() && i == 5 || kinds[s.Input] == "load" && (s.When == "" || kinds[strings.TrimPrefix(s.When, "!")] == "analyze")
		}
		if !ok || (s.Kind != "analyze" && s.Kind != "plan" && s.Kind != "summary" && (s.Prompt != uuid.Nil || s.Combo != uuid.Nil)) {
			return fmt.Errorf("invalid operation or reference at %s", s.ID)
		}
		kinds[s.ID] = s.Kind
	}
	for project, m := range r.Projects {
		if r.Notifies() && !stepName.MatchString(m.Channel) || !r.Notifies() && m.Channel != "" {
			return fmt.Errorf("invalid channel mapping")
		}
		if r.Creates() {
			if m.Mode != "suggest" && m.Mode != "confirm" && m.Mode != "auto" || m.MaxChildren < 1 || m.MaxChildren > 12 {
				return fmt.Errorf("explicit mode and child limit required")
			}
		} else if m.Mode != "" || m.MaxChildren != 0 {
			return fmt.Errorf("invalid creation policy")
		}
		id, err := uuid.Parse(project)
		if err != nil || id == uuid.Nil || id.String() != project || len(m.Choices) > 32 {
			return fmt.Errorf("invalid project mapping")
		}
		for _, v := range m.Choices {
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("empty caller choice")
			}
		}
		if m.OnCreate && m.OnLabel == "" || strings.TrimSpace(m.OnLabel) != m.OnLabel {
			return fmt.Errorf("invalid label trigger")
		}
		if _, err = r.Resolve(id, ""); err != nil {
			return err
		}
	}
	return nil
}

func (r Recipe) Resolve(project uuid.UUID, requested string) (Parameters, error) {
	m, ok := r.Projects[project.String()]
	if !ok {
		return Parameters{}, fmt.Errorf("project outside scope")
	}
	label := Parameters{r.DefaultLabel, "default"}
	if m.Label != "" {
		label = Parameters{m.Label, "project"}
	}
	if m.InvokeLabel != "" {
		label = Parameters{m.InvokeLabel, "invoke"}
	}
	if requested != "" {
		allowed := false
		for _, choice := range m.Choices {
			if choice == requested {
				allowed = true
			}
		}
		if !allowed {
			return Parameters{}, fmt.Errorf("caller override denied")
		}
		label = Parameters{requested, "caller"}
	}
	for _, s := range r.Steps {
		if s.Kind == "label" && strings.TrimSpace(label.Label) == "" {
			return Parameters{}, fmt.Errorf("missing label mapping for project %s", project)
		}
	}
	return label, nil
}
