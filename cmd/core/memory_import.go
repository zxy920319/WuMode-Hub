package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"io"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"
)

func parseMemoryImport(name, data string) ([]db.PersonalMemory, error) {
	const limit = 1 << 20
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(raw) > limit || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:/") {
		return nil, badMemory
	}
	entries := []db.PersonalMemory{}
	add := func(name string, raw []byte) error {
		if !utf8.Valid(raw) || bytes.ContainsRune(raw, 0) {
			return badMemory
		}
		ext := strings.ToLower(path.Ext(name))
		switch ext {
		case ".md", ".txt":
			entries = append(entries, db.PersonalMemory{Title: strings.TrimSuffix(path.Base(name), path.Ext(name)), Category: "note", Origin: name, Body: string(raw)})
		case ".json":
			var bag struct {
				Format  string
				Entries []db.PersonalMemory
			}
			if json.Unmarshal(raw, &bag) != nil || bag.Format != "wumode-personal-v1" || len(bag.Entries) == 0 {
				return badMemory
			}
			entries = append(entries, bag.Entries...)
		case ".jsonl":
			for _, line := range bytes.Split(raw, []byte("\n")) {
				if len(bytes.TrimSpace(line)) == 0 {
					continue
				}
				var entry db.PersonalMemory
				if json.Unmarshal(line, &entry) != nil {
					return badMemory
				}
				entries = append(entries, entry)
				if len(entries) > 100 {
					return badMemory
				}
			}
		default:
			return badMemory
		}
		return nil
	}
	if !strings.EqualFold(path.Ext(name), ".zip") {
		err = add(name, raw)
		return entries, err
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) > 100 {
		return nil, badMemory
	}
	left := limit
	for _, f := range z.File {
		if !fs.ValidPath(f.Name) || !f.Mode().IsRegular() || strings.ContainsAny(f.Name, "\\:") || f.UncompressedSize64 > uint64(left) {
			return nil, badMemory
		}
		s, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(s, int64(left+1)))
		s.Close()
		left -= len(b)
		if err != nil || left < 0 || add(f.Name, b) != nil {
			return nil, badMemory
		}
	}
	return entries, nil
}

// Project packages are suggestions. Reissue IDs within the destination,
// never carry over the source's grants, scope, revision or proof events.
func (m *workSession) importLessons(in memoryCommand, head, slug string) (any, error) {
	if !m.owner && !m.business {
		return nil, deniedMemory
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	var bag struct {
		Format  string
		Entries []lessonVersion
	}
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &bag) != nil || bag.Format != "wumode-lessons-v1" || len(bag.Entries) == 0 || len(bag.Entries) > 100 {
		return nil, badMemory
	}
	changes := []memoryChange{}
	seen := map[string]bool{}
	for _, row := range bag.Entries {
		fingerprint := digest([]string{"projects/" + slug, strings.TrimSpace(row.Body), row.Context})
		id := uuid.NewSHA1(m.scope, []byte(fingerprint))
		entry := db.PersonalMemory{ID: id, Title: row.Title, Body: row.Body, Category: "lesson", Context: row.Context}
		if !validEntry(personalRequest{ID: id, RequestID: id, Title: row.Title, Body: row.Body, Category: "lesson", Context: row.Context}) {
			return nil, badMemory
		}
		var exists bool
		err = m.tx.QueryRow(m.ctx, `SELECT EXISTS(SELECT FROM memory_writes WHERE workspace_id=$1 AND project_id=$2 AND (fingerprint=$3 OR lesson=$4)) OR EXISTS(SELECT FROM memory_proposals WHERE workspace_id=$1 AND scope_id=$2 AND payload->>'ID'=$4::uuid::text)`, m.ws, m.scope, fingerprint, id).Scan(&exists)
		if err != nil {
			return nil, err
		}
		action := "candidate"
		if exists || seen[fingerprint] {
			action = "same"
		}
		seen[fingerprint] = true
		changes = append(changes, memoryChange{Action: action, Entry: entry})
	}
	preview := digest([]any{m.scope, head, changes})
	if in.Action == "preview" {
		return map[string]any{"Preview": preview, "Changes": changes}, nil
	}
	if in.Preview != preview {
		return nil, conflictMemory
	}
	if len(in.Selected) == 0 {
		return nil, badMemory
	}
	done := map[int]bool{}
	written := 0
	for _, i := range in.Selected {
		if i < 0 || i >= len(changes) || done[i] {
			return nil, badMemory
		}
		done[i] = true
		if changes[i].Action == "same" {
			continue
		}
		e := changes[i].Entry
		cmd := memoryCommand{personalRequest: personalRequest{Action: "propose", ID: e.ID, RequestID: in.RequestID, Title: e.Title, Body: e.Body, Category: e.Category, Context: e.Context}, Project: m.scope, Evidence: "import/" + digest(data)}
		if _, err = m.apply(cmd, false); err != nil {
			return nil, err
		}
		written++
	}
	return map[string]any{"Status": "pending", "Count": written}, nil
}
