package knowledge

import (
	"context"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"
)

type sampleTree map[string]string

func (s sampleTree) Commit() string { return strings.Repeat("a", 40) }
func (s sampleTree) Paths() []string {
	var names []string
	for k := range s {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
func (s sampleTree) BlobID(k string) (string, bool) { _, ok := s[k]; return "test", ok }
func (s sampleTree) Read(_ context.Context, k string, _ int64) ([]byte, error) {
	v, ok := s[k]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(v), nil
}

const logName = "data/projects/demo/CHANGELOG.md"
const logEntry = "- 2026-01-02 [example/demo#17](https://github.com/example/demo/pull/17) 搜索无结果时提示修改关键词。 <!-- change:github-4242-pr-17 2026-01-02T23:59:00Z -->"

func sample() sampleTree {
	return sampleTree{"registry/projects.yaml": `projects:
- project_id: ` + demoID + `
  slug: demo
  repositories:
  - {repository_id: "4242", name: example/demo, branch: main}
  - {repository_id: "123", name: example/other, branch: main}
`, "registry/spaces.yaml": "spaces: []", "data/projects/demo/project.md": demoDoc,
		logName:                "# Log\n" + logEntry + "\n" + logEntry + "\n" + strings.NewReplacer("4242", "123", "example/demo", "example/other").Replace(logEntry),
		"templates/example.md": "excluded", "data/projects/demo/index.md": "excluded", "data/projects/demo/demo.png": "excluded"}
}
func TestCorpus(t *testing.T) {
	tree := sample()
	c, err := LoadCorpus(t.Context(), tree, known, 4096)
	if err != nil {
		t.Fatal(err)
	}
	d := c.Documents["change:github-4242-pr-17"]
	if len(c.Documents) != 3 || d.Markdown != logEntry || d.BodyLine != 2 || c.Documents["change:github-123-pr-17"].BodyLine != 4 {
		t.Fatal("change identity or location")
	}
	if partial, err := LoadCorpus(t.Context(), tree, known, 20); partial != nil || err == nil {
		t.Fatal("input budget")
	}
	for k, v := range map[string]string{
		logName:                          logEntry + "\n" + strings.Replace(logEntry, "2026-01-02", "2026-01-03", 1),
		"data/projects/demo/project.md":  "# Wrong",
		"registry/projects.yaml":         strings.Replace(tree["registry/projects.yaml"], "slug: demo", "slug: demo\n  includes: ['note:missing']", 1),
		"data/projects/demo/conflict.md": strings.ReplaceAll(demoDoc, "project:", "note:"),
	} {
		bad := sample()
		bad[k] = v
		if partial, err := LoadCorpus(t.Context(), bad, known, 4096); partial != nil || err == nil {
			t.Fatal(k)
		}
	}
	note := strings.NewReplacer("project:"+demoID, "note:same", "type: project", "type: note").Replace(demoDoc)
	tree["data/projects/demo/a.md"] = note
	tree["data/projects/demo/b.md"] = note
	if partial, err := LoadCorpus(t.Context(), tree, known, 4096); partial != nil || err == nil {
		t.Fatal("duplicate id")
	}
}
func TestCorpusSkipsLegacyAliasCopies(t *testing.T) {
	tree := sample()
	tree["registry/projects.yaml"] = strings.Replace(tree["registry/projects.yaml"], "slug: demo", "slug: demo\n  aliases: [old-demo]", 1)
	tree["data/projects/old-demo/project.md"] = demoDoc
	c, err := LoadCorpus(t.Context(), tree, known, 4096)
	if err != nil || len(c.Documents) != 3 {
		t.Fatalf("legacy alias directory was indexed: %v", err)
	}
	spaces, err := ReadRegistry([]byte(`projects:
- project_id: `+demoID+`
  slug: demo
  spaces: [wumode]
`), []byte(`spaces:
- id: wumode
  aliases: [other-space]
  name: WuMode
`), known)
	if err != nil {
		t.Fatal(err)
	}
	if !legacyAliasDirectory(spaces, "data/spaces/other-space/space.md") || legacyAliasDirectory(spaces, "data/spaces/wumode/space.md") {
		t.Fatal("space alias path classification")
	}
}
func TestFullArchive(t *testing.T) {
	dir := os.Getenv("MI_CORPUS")
	if dir == "" {
		t.Skip("optional Git archive")
	}
	tree := sampleTree{}
	archive := os.DirFS(dir)
	err := fs.WalkDir(archive, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(archive, name)
		tree[name] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := LoadCorpus(t.Context(), tree, func(string) bool { return true }, 1<<20)
	if err != nil || len(c.Documents) != 28 {
		t.Fatalf("archive documents=%d err=%v", len(c.Documents), err)
	}
	for _, doc := range c.Documents {
		var b strings.Builder
		for _, chunk := range SplitDocument(doc) {
			b.WriteString(chunk.Text)
		}
		if b.String() != doc.Body {
			t.Fatal(doc.ID)
		}
	}
}
