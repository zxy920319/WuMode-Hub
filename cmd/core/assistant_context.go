package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
)

// An omitted field retains the old wire contract. Even explicit null or ""
// must not silently downgrade an attempted selection to a legacy request.
type contextMode string

func (m *contextMode) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil || !slices.Contains([]string{"snapshot", "clean", "normal", "native"}, s) {
		return fmt.Errorf("invalid context mode")
	}
	*m = contextMode(s)
	return nil
}

func validAssistantContextFields(in assistantInput, native bool) bool {
	if native {
		return in.ContextMode == "" && in.CleanBrief == ""
	}
	if in.ContextProtocol != 0 || in.ContextModes != nil || in.ContextReceipt != nil || in.ContextReads != nil {
		return false
	}
	if in.ContextMode == "" {
		return in.Action != "review" && in.Action != "develop" && in.CleanBrief == ""
	}
	if in.ContextMode == "clean" {
		return in.Action == "review" && strings.TrimSpace(in.CleanBrief) != "" && len(in.CleanBrief) <= 6000 && !db.SensitiveFact(in.CleanBrief)
	}
	return (in.Action == "review" || in.Action == "develop") && in.CleanBrief == ""
}

var toolVersion = regexp.MustCompile("^[a-zA-Z0-9._+-]{1,96}$")

func validContextModes(in assistantInput, agents []string) bool {
	for k, v := range in.ContextModes {
		if in.ContextProtocol != 1 || !toolVersion.MatchString(v) {
			return false
		}
		switch k {
		case "review.local.clean", "review.local.normal", "review.local.native":
			if !in.Ready || in.Provider != "local" {
				return false
			}
		case "review.codex.clean", "review.codex.normal", "review.codex.native":
			if !in.Ready || in.Provider != "codex" {
				return false
			}
		case "develop.codex.normal", "develop.codex.native":
			if !slices.Contains(agents, "codex") {
				return false
			}
		default:
			return false
		}
	}
	return true
}

type contextBinding struct {
	Mode     contextMode `json:"mode"`
	Key      string      `json:"key"`
	Version  string      `json:"version"`
	Digest   string      `json:"digest"`
	Compiled bool        `json:"compiled"`
	Category string      `json:"category"`
}

func (b *contextBinding) live(in assistantInput, modes map[string]string) bool {
	return b == nil || in.ContextProtocol == 1 && modes[b.Key] == b.Version && b.Version != ""
}

func contextError(w http.ResponseWriter) {
	w.WriteHeader(409)
	json.NewEncoder(w).Encode(map[string]string{"reason": "context_unavailable"})
}

// Only this projection can leave the review coordinator. Never send the
// owner preview, publications, attachments, or the raw ticket to a tool.
type reviewFields struct {
	Title      string
	Definition struct {
		Description string
		Scope       []string
		Out         []string `json:"out_of_scope"`
		Acceptance  []struct {
			ID, Text string
			Required bool
		}
	}
}

func buildContext(mode contextMode, purpose, tool, brief string, modes map[string]string, project, ticket uuid.UUID, current db.RemoteContextRow) (*contextBinding, string, error) {
	if mode == "snapshot" {
		return nil, "", nil
	}
	snapshot, raw := current.SnapshotID, current.CanonicalJson
	key := purpose + "." + tool + "." + string(mode)
	invalid := fmt.Errorf("context unavailable")
	if modes[key] == "" {
		return nil, "", invalid
	}
	b := &contextBinding{Mode: mode, Key: key, Version: modes[key], Compiled: mode == "normal"}
	material := brief
	if mode == "clean" {
		if purpose != "review" || (tool != "local" && tool != "codex") || strings.TrimSpace(brief) == "" {
			return nil, "", invalid
		}
		b.Category = "brief"
	} else {
		var data struct {
			Ticket      json.RawMessage
			Instruction *struct {
				Body     string
				Revision int64
			}
			Specs []struct {
				Body     string
				ID       uuid.UUID
				Revision int64
			}
			Ancestors []struct {
				ID         uuid.UUID `json:"ticket_id"`
				Version    int64     `json:"task_version"`
				Definition struct {
					Goal, Description string
					Scope             []string
					Acceptance        []struct {
						ID, Text string
						Required bool
					}
				}
			}
			Dependencies []struct {
				ID           uuid.UUID `json:"ticket_id"`
				State        string
				CompletionID string `json:"completion_id"`
				ResultCommit string `json:"result_commit"`
				Summary      string
			}
		}
		var source reviewFields
		if json.Unmarshal([]byte(raw), &data) != nil || json.Unmarshal(data.Ticket, &source) != nil || source.Title == "" {
			return nil, "", invalid
		}
		if purpose == "review" {
			payload, _ := json.Marshal(source)
			material = string(payload)
			b.Category = "ticket"
		} else {
			var t struct {
				Definition struct {
					Goal  string
					Specs []uuid.UUID `json:"spec_ids"`
				}
			}
			if json.Unmarshal(data.Ticket, &t) != nil {
				return nil, "", invalid
			}
			goal := strings.TrimSpace(t.Definition.Goal)
			if goal == "" {
				goal = source.Title
			}
			b.Category = "goal"
			material = goal
			if mode == "normal" {
				b.Category = "requirements"
				docs := map[uuid.UUID]string{}
				for _, spec := range data.Specs {
					if spec.ID == uuid.Nil || spec.Revision < 1 || spec.Body == "" || docs[spec.ID] != "" {
						return nil, "", invalid
					}
					docs[spec.ID] = spec.Body
				}
				for _, id := range t.Definition.Specs {
					if docs[id] == "" {
						return nil, "", invalid
					}
				}
				for _, parent := range data.Ancestors {
					if parent.ID == uuid.Nil || parent.Version < 1 {
						return nil, "", invalid
					}
				}
				for _, dep := range data.Dependencies {
					if dep.ID == uuid.Nil || dep.State != "done" || dep.CompletionID == "" {
						return nil, "", invalid
					}
				}
				if data.Instruction == nil || data.Instruction.Revision < 1 || data.Instruction.Body == "" {
					return nil, "", invalid
				}
				payload, _ := json.Marshal(map[string]any{"goal": goal, "ticket": source, "instruction": data.Instruction, "specs": data.Specs, "ancestors": data.Ancestors, "dependencies": data.Dependencies})
				material = string(payload)
			}
		}
		if mode == "normal" {
			// Compile a fresh destination-specific input. Its only source is the
			// immutable, already authorized snapshot. No self-audience payload reuse.
			ref := cp.SourceRef{Source: "hub", ObjectID: ticket.String(), Version: snapshot.String(), Locator: b.Category}
			input := cp.Input{Basis: cp.Basis{ProjectID: project.String(), TicketID: ticket.String(), SnapshotID: snapshot.String(), RowVersion: current.RowVersion, State: current.State}, Blocks: []cp.Block{{ID: b.Category, Kind: b.Category, Authority: "requirement", Required: true, Text: material, Refs: []cp.SourceRef{ref}}}}
			use := "review"
			if purpose == "develop" {
				use = "handoff"
			}
			result, err := cp.Compile(input, cp.Options{Purpose: use, Mode: "full", Format: "json", Budget: 54000})
			if err != nil || result.Status != "complete" || len(result.Omitted) > 0 {
				return nil, "", invalid
			}
			// Advice belongs to the coordinator. Keep the model material stable
			// across claim/start and exclude internal identifiers from review.
			var blocks []cp.Block
			wire, ok := result.Payload.(json.RawMessage)
			if !ok || json.Unmarshal(wire, &blocks) != nil || len(blocks) != 2 || blocks[0].ID != b.Category {
				return nil, "", invalid
			}
			if purpose == "review" {
				blocks[0].Refs = nil
			}
			payload, err := json.Marshal(blocks[:1])
			if err != nil {
				return nil, "", invalid
			}
			material = string(payload)
		} else if mode != "native" {
			return nil, "", invalid
		}
	}
	if len(material) > 56000 {
		return nil, "", invalid
	}
	b.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(material)))
	return b, material, nil
}

func matchesContext(a, b *contextBinding) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func validContextReads(b *contextBinding, reads []string) bool {
	if b == nil || b.Mode != "native" {
		return reads == nil
	}
	if reads == nil || len(reads) > 4 {
		return false
	}
	for i, s := range reads {
		if !slices.Contains([]string{"Description", "Scope", "out_of_scope", "Acceptance"}, s) || slices.Contains(reads[:i], s) {
			return false
		}
	}
	return true
}
