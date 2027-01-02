package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	portableCount  = 64
	portableTotal  = 1 << 20
	portableSingle = 512 << 10
)

type portableFile struct {
	Path string
	Data []byte
}
type portableChoice struct{ Action, Destination string }
type portableRow struct {
	Path, Status, SHA256 string
	Size                 int
	Missing              bool
}

func portableKey(name string) string { return cases.Fold().String(norm.NFC.String(name)) }
func portableName(name string) bool {
	if !fs.ValidPath(name) || len(name) > 512 || strings.ContainsAny(name, "\\:<>\"|?*") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(portableKey(name), "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "~") || strings.TrimSpace(part) != part || strings.HasSuffix(part, ".") || len(part) > 240 {
			return false
		}
		base, _, _ := strings.Cut(part, ".")
		switch base {
		case "registry", "permissions", "grants", "receipts", "erasures", "forgotten", "forget", "authorization", "memory_actions", "memory_writes", "lessons", "project", "index", "changelog", "con", "aux", "nul", "prn":
			return false
		}
		if len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '0' && base[3] <= '9' {
			return false
		}
	}
	return true
}
func portableKind(name string) bool {
	return portableName(name) && (strings.HasSuffix(name, ".md") || memorydir.Attachment(name))
}

// Read one entry at a time through an independent output bound. Never extract
// an archive path onto the host. A malformed container invalidates the batch.
func unpackFiles(files []portableFile) (map[string][]byte, error) {
	if len(files) == 0 || len(files) > portableCount {
		return nil, badMemory
	}
	out := map[string][]byte{}
	seen := map[string]bool{}
	left := portableTotal
	put := func(name string, b []byte) error {
		key := portableKey(name)
		if !portableName(name) || seen[key] || len(b) > portableSingle || len(b) > left {
			return badMemory
		}
		seen[key] = true
		out[name] = bytes.Clone(b)
		if out[name] == nil {
			out[name] = []byte{}
		}
		left -= len(b)
		return nil
	}
	for _, file := range files {
		if !strings.HasSuffix(strings.ToLower(file.Path), ".zip") {
			if e := put(file.Path, file.Data); e != nil {
				return nil, e
			}
			continue
		}
		if len(files) != 1 || !portableName(file.Path) || len(file.Data) > portableTotal+65536 {
			return nil, badMemory
		}
		z, e := zip.NewReader(bytes.NewReader(file.Data), int64(len(file.Data)))
		if e != nil || len(z.File) > portableCount {
			return nil, badMemory
		}
		for _, item := range z.File {
			if item.NonUTF8 || item.Flags&1 != 0 || item.Method != zip.Store && item.Method != zip.Deflate {
				return nil, badMemory
			}
			if item.Mode().IsDir() {
				if !strings.HasSuffix(item.Name, "/") || !portableName(strings.TrimSuffix(item.Name, "/")) || item.UncompressedSize64 != 0 {
					return nil, badMemory
				}
				continue
			}
			if !item.Mode().IsRegular() || item.UncompressedSize64 > uint64(min(left, portableSingle)) {
				return nil, badMemory
			}
			stream, e := item.Open()
			if e != nil {
				return nil, badMemory
			}
			b, e := io.ReadAll(io.LimitReader(stream, int64(min(left, portableSingle))+1))
			closeErr := stream.Close()
			if e != nil || closeErr != nil || uint64(len(b)) != item.UncompressedSize64 || put(item.Name, b) != nil {
				return nil, badMemory
			}
		}
	}
	if len(out) == 0 {
		return nil, badMemory
	}
	return out, nil
}

func missingReference(name string, b []byte, exists func(string) bool) bool {
	if !strings.HasSuffix(name, ".md") {
		return false
	}
	for _, ref := range destinations(string(b)) {
		u, e := url.Parse(ref)
		if e != nil {
			return true
		}
		if u.IsAbs() || u.Host != "" || u.Path == "" {
			continue
		}
		target := path.Join(path.Dir(name), u.Path)
		if path.IsAbs(u.Path) || !portableKind(target) || !exists(target) {
			return true
		}
	}
	return false
}

func (m *workSession) portable(in memoryCommand, v *db.MemoryView) (any, error) {
	if in.Version != v.Commit {
		return nil, conflictMemory
	}
	tree, e := memorydir.Scan(m.ctx, m.memoryDir)
	if e != nil || tree.Commit() != v.Commit {
		return nil, conflictMemory
	}
	prefix := "data/projects/" + v.Project.Slug + "/"
	allowed := map[string]bool{}
	for _, d := range v.Documents {
		if rel, ok := strings.CutPrefix(d.Path, prefix); ok && d.Scope == "project" && portableKind(rel) && strings.HasPrefix(d.ID, "note:free-") {
			allowed[rel] = true
		}
	}
	existing := map[string]string{}
	for _, name := range tree.Paths() {
		rel, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		k := portableKey(rel)
		if existing[k] != "" {
			return nil, conflictMemory
		}
		existing[k] = rel
		if m.owner && memorydir.Attachment(rel) && portableKind(rel) {
			allowed[rel] = true
		}
	}
	if in.Action == "file_export" {
		if in.Origin != "" {
			d, ok := v.Documents[in.Origin]
			if !ok || d.Type == "change" || !strings.HasSuffix(d.Path, ".md") || in.Path != "" || len(in.Paths) > 0 {
				return nil, deniedMemory
			}
			data, e := tree.Read(m.ctx, d.Path, portableSingle)
			if e != nil {
				return nil, badMemory
			}
			return memoryResult{"Version": v.Commit, "Filename": path.Base(d.Path), "Data": data, "SHA256": fmt.Sprintf("%x", sha256.Sum256(data))}, nil
		}
		return m.download(in, tree, prefix, allowed)
	}
	files, e := unpackFiles(in.Files)
	if e != nil {
		return nil, e
	}
	registry := knowledge.Registry{Projects: map[string]knowledge.Project{v.Project.ID: v.Project}, Slugs: map[string]string{v.Project.Slug: v.Project.ID}}
	editable := func(name string, b []byte) bool {
		if !portableKind(name) {
			return false
		}
		if memorydir.Attachment(name) {
			return m.owner
		}
		if !utf8.Valid(b) {
			return false
		}
		d, e := registry.ParseDocument(prefix+name, string(b))
		return e == nil && d.Free
	}
	token := digest([]any{m.ws, m.scope, m.actor, v.Commit, files})
	commit := in.Action == "file_import"
	if commit && in.Preview != token {
		return nil, conflictMemory
	}
	for name := range in.Choices {
		if _, ok := files[name]; !ok {
			return nil, badMemory
		}
	}
	rows := []portableRow{}
	changes := map[string][]byte{}
	claimed := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b := files[name]
		row := portableRow{Path: name, Status: "new", Size: len(b), SHA256: fmt.Sprintf("%x", sha256.Sum256(b))}
		actual := existing[portableKey(name)]
		if !editable(name, b) || actual != "" && (actual != name || !allowed[name]) {
			row.Status = "rejected"
		} else if actual != "" {
			old, e := tree.Read(m.ctx, prefix+name, knowledge.CorpusLimit)
			if e != nil {
				return nil, e
			}
			switch {
			case bytes.Equal(old, b):
				row.Status = "identical"
			case !editable(name, old):
				row.Status = "rejected"
			default:
				row.Status = "conflict"
			}
		}
		rows = append(rows, row)
		if !commit {
			continue
		}
		choice := in.Choices[name]
		if choice.Action == "skip" {
			continue
		}
		if row.Status == "rejected" {
			return nil, badMemory
		}
		dest := name
		switch choice.Action {
		case "":
			if row.Status != "new" {
				continue
			}
		case "replace":
			if !in.Confirm || row.Status != "conflict" {
				return nil, conflictMemory
			}
		case "save_as":
			dest = choice.Destination
			if path.Ext(dest) != path.Ext(name) || !editable(dest, b) || existing[portableKey(dest)] != "" {
				return nil, conflictMemory
			}
		default:
			return nil, badMemory
		}
		key := portableKey(dest)
		if claimed[key] {
			return nil, conflictMemory
		}
		claimed[key] = true
		changes[prefix+dest] = b
	}
	if !commit {
		available := maps.Clone(allowed)
		for _, r := range rows {
			if r.Status != "rejected" {
				available[r.Path] = true
			}
		}
		for i, r := range rows {
			if r.Status != "rejected" {
				rows[i].Missing = missingReference(r.Path, files[r.Path], func(s string) bool { return available[s] })
			}
		}
		return memoryResult{"Version": v.Commit, "Preview": token, "Items": rows}, nil
	}
	if len(changes) > 0 {
		if _, e = m.stageFiles(v.Commit, changes); e != nil {
			return nil, e
		}
	}
	return map[string]any{"Operation": in.Action, "Version": v.Commit, "Status": "unchanged", "Written": len(changes), "RequestID": in.RequestID}, nil
}

func (m *workSession) download(in memoryCommand, tree *memorydir.Snapshot, prefix string, allowed map[string]bool) (any, error) {
	out := memoryResult{"Version": tree.Commit()}
	names := in.Paths
	if in.Path != "" {
		if len(names) != 0 || !strings.HasSuffix(in.Path, ".md") {
			return nil, badMemory
		}
		names = []string{in.Path}
	} else if len(names) == 0 {
		names = slices.Sorted(maps.Keys(allowed))
	}
	if len(names) == 0 || len(names) > portableCount {
		return nil, badMemory
	}
	selected := map[string]bool{}
	for _, name := range names {
		if !allowed[name] || selected[name] {
			return nil, deniedMemory
		}
		selected[name] = true
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	left := portableTotal
	rows := []portableRow{}
	for _, name := range names {
		b, e := tree.Read(m.ctx, prefix+name, int64(min(left, portableSingle)))
		if e != nil {
			return nil, badMemory
		}
		left -= len(b)
		rows = append(rows, portableRow{Path: name, Status: "exported", SHA256: fmt.Sprintf("%x", sha256.Sum256(b)), Size: len(b), Missing: missingReference(name, b, func(s string) bool { return selected[s] })})
		if in.Path != "" {
			out["Filename"] = path.Base(name)
			out["Data"] = b
			out["Items"] = rows
			return out, nil
		}
		w, e := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(b); e != nil {
			return nil, e
		}
	}
	if e := writer.Close(); e != nil {
		return nil, e
	}
	if buf.Len() > portableTotal+65536 {
		return nil, badMemory
	}
	out["Filename"] = "knowledge.zip"
	out["Data"] = buf.Bytes()
	out["Items"] = rows
	return out, nil
}
