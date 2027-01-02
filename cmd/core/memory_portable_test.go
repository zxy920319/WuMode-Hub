package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestDirectoryPortable(t *testing.T) {
	ctx := t.Context()
	t.Setenv("PATH", "")
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	type reply struct {
		Version, Status, Preview string
		Data                     []byte
		Items                    []portableRow
		Written                  int
	}
	type client func(memoryCommand, bool) reply
	setup := func() (string, client) {
		w, p := uuid.New(), uuid.New()
		s := ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: w}, memoryDir: t.TempDir()}
		must(s.store.Bootstrap(ctx, uuid.NewString()))
		_, e := db.New(s.store.Pool).CreateProject(ctx, db.CreateProjectParams{WorkspaceID: w, ID: p, ProjectKey: "PORT", Name: "transport", DefaultTicketType: "general"})
		must(e)
		dir := filepath.Join(s.memoryDir, "data", "projects", "demo")
		must(os.MkdirAll(dir, 0700))
		must(os.Mkdir(filepath.Join(s.memoryDir, "registry"), 0700))
		must(os.WriteFile(filepath.Join(s.memoryDir, "registry", "projects.yaml"), []byte("projects: [{project_id: "+p.String()+", slug: demo}]"), 0600))
		must(os.WriteFile(filepath.Join(s.memoryDir, "registry", "spaces.yaml"), []byte("spaces: []"), 0600))
		must(os.WriteFile(filepath.Join(dir, "project.md"), []byte("---\nschema_version: '1.0'\nid: project:"+p.String()+"\ntype: project\nproject_id: "+p.String()+"\ntitle: Demo\nscope: project\nrevision: 1\nupdated_at: '2026-01-02T00:00:00Z'\nsource: {system: file, ref: demo}\n---\n# Demo\n"), 0600))
		must(s.reconcileDirectory(ctx, false))
		return dir, func(in memoryCommand, ok bool) reply {
			t.Helper()
			in.Project = p
			in.Decision = "explicit"
			b, e := s.runMemory(ctx, in, workCaller{owner: true, actor: w, project: p})
			if !ok {
				if e == nil {
					t.Fatal("unexpected success", in.Action)
				}
				return reply{}
			}
			if e != nil {
				t.Fatal(in.Action, e)
			}
			var out reply
			must(json.Unmarshal(b, &out))
			return out
		}
	}
	source, a := setup()
	target, b := setup()
	files := []portableFile{{"中文 1/read.md", []byte("---\ntags: [demo]\n---\n# One\n![图](../图%201.png)\n[read](../b/read.md)\n~~~\n[x](no.md)\n~~~\n[link](https://example.invalid)")}, {"b/read.md", []byte("body\r\n[x](missing.md)")}, {"图 1.png", []byte{0, 255, 1}}}
	preview := func(c client, f []portableFile) (memoryCommand, reply) {
		cmd := memoryCommand{Files: f, Version: c(memoryCommand{personalRequest: personalRequest{Action: "file_list"}}, true).Version}
		cmd.Action = "file_preview"
		res := c(cmd, true)
		cmd.Action = "file_import"
		cmd.Preview = res.Preview
		cmd.RequestID = uuid.New()
		return cmd, res
	}
	cmd, r := preview(a, files)
	if len(r.Items) != 3 || !r.Items[0].Missing || r.Items[1].Missing {
		t.Fatal(r.Items)
	}
	result := a(cmd, true)
	if result.Status != "searchable" || a(cmd, true).Version != result.Version {
		t.Fatal("replay")
	}
	get := memoryCommand{Version: result.Version}
	get.Action = "file_export"
	zipData := a(get, true).Data
	get.Path = files[0].Path
	if !bytes.Equal(a(get, true).Data, files[0].Data) {
		t.Fatal("raw markdown changed")
	}
	cmd, _ = preview(b, []portableFile{{"knowledge.zip", zipData}})
	if b(cmd, true).Written != 3 {
		t.Fatal("round trip")
	}
	for _, file := range files {
		for _, root := range []string{source, target} {
			got, e := os.ReadFile(filepath.Join(root, file.Path))
			must(e)
			if !bytes.Equal(got, file.Data) {
				t.Fatal(file.Path)
			}
		}
	}
	cmd, _ = preview(b, files)
	if b(cmd, true).Status != "unchanged" {
		t.Fatal("duplicate")
	}
	files[1].Data = []byte("replacement")
	cmd, _ = preview(b, files)
	if b(cmd, true).Written != 0 {
		t.Fatal("implicit overwrite")
	}
	cmd.RequestID = uuid.New()
	cmd.Choices = map[string]portableChoice{"b/read.md": {Action: "save_as", Destination: "b/copy.md"}}
	if b(cmd, true).Written != 1 {
		t.Fatal("save as")
	}
	cmd, _ = preview(b, files)
	cmd.Choices = map[string]portableChoice{"b/read.md": {Action: "replace"}}
	b(cmd, false)
	cmd.Confirm = true
	if b(cmd, true).Written != 1 {
		t.Fatal("replace")
	}
	files[1].Data = []byte("stale")
	cmd, _ = preview(b, files)
	cmd.Choices = map[string]portableChoice{"b/read.md": {Action: "replace"}}
	cmd.Confirm = true
	path := filepath.Join(target, "b/read.md")
	must(os.WriteFile(path, []byte("external"), 0600))
	b(cmd, false)
	got, e := os.ReadFile(path)
	must(e)
	if string(got) != "external" {
		t.Fatal("lost external edit")
	}
}

func TestPortableReject(t *testing.T) {
	z := func(name string, mode os.FileMode, body string) portableFile {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		h := zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		f, e := w.CreateHeader(&h)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte(body)); e != nil {
			t.Fatal(e)
		}
		if w.Close() != nil {
			t.Fatal("zip")
		}
		return portableFile{"x.zip", b.Bytes()}
	}
	for _, name := range []string{"../a.md", "/a.md", "C:/a.md", "a\\b.md", ".git/a.md", "registry/projects.yaml", "permissions.md", "receipts/a.md", "erasures/log.md", "a/../b.md", "lessons/a.md"} {
		if _, e := unpackFiles([]portableFile{z(name, 0600, "x")}); e == nil {
			t.Fatal(name)
		}
	}
	for _, files := range [][]portableFile{
		{z("a.md", os.ModeSymlink, "/outside")},
		{z("a.md", 0600, strings.Repeat("x", portableSingle+1))},
		{{"a.zip", []byte("bad")}},
		{{"é.md", nil}, {"e\u0301.md", nil}},
		{{"A.md", nil}, {"a.md", nil}},
	} {
		if _, e := unpackFiles(files); e == nil {
			t.Fatal("unsafe batch")
		}
	}
}
