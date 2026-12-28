// Command change-index produces a reviewable Git patch on stdout. It has no
// GitHub credentials and never modifies a checkout or publishes a branch.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

type inputPage struct {
	Context struct {
		Project string `json:"project_id"`
		Items   []struct {
			Key     string                `json:"key"`
			Archive string                `json:"archive"`
			Merge   knowledge.ChangeIndex `json:"merge"`
		} `json:"items"`
	} `json:"context"`
}

func main() {
	repo := flag.String("memory", "", "Memory PR worktree")
	project := flag.String("project", "", "authorized project UUID")
	flag.Parse()
	if *repo == "" || *project == "" || flag.NArg() != 0 || build(*repo, *project, os.Stdin, os.Stdout) != nil {
		fmt.Fprintln(os.Stderr, "Check authorized Hub pages, project mapping and original Memory file. No patch applied.")
		os.Exit(1)
	}
}

func build(dir, id string, in io.Reader, out io.Writer) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	projects, err := root.ReadFile("registry/projects.yaml")
	if err != nil {
		return err
	}
	spaces, err := root.ReadFile("registry/spaces.yaml")
	if err != nil {
		return err
	}
	registry, err := knowledge.ReadRegistry(projects, spaces, func(string) bool { return true })
	if err != nil {
		return err
	}
	project, ok := registry.Projects[id]
	if !ok {
		return knowledge.ErrRegistry
	}
	path := "data/projects/" + project.Slug + "/CHANGELOG.md"
	info, e := root.Lstat(path)
	if e != nil && !errors.Is(e, os.ErrNotExist) || e == nil && !info.Mode().IsRegular() {
		return knowledge.ErrDocument
	}
	raw, e := root.ReadFile(path)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	// Git may check out LF blobs as CRLF on Windows.
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	limit := &io.LimitedReader{R: in, N: 16 << 20}
	dec := json.NewDecoder(limit)
	var rows []knowledge.ChangeIndex
	pages := 0
	for {
		var page inputPage
		if err = dec.Decode(&page); err == io.EOF {
			break
		}
		if err != nil || page.Context.Project != id || page.Context.Items == nil {
			return knowledge.ErrRegistry
		}
		pages++
		for _, item := range page.Context.Items {
			if item.Archive == "review" {
				fmt.Fprintln(os.Stderr, "Skipped a change requiring summary review.")
				continue
			}
			if item.Archive != "ready" || item.Key != item.Merge.Key() {
				return knowledge.ErrDocument
			}
			rows = append(rows, item.Merge)
		}
	}
	if pages == 0 || limit.N == 0 {
		return knowledge.ErrDocument
	}
	name, updated, err := registry.MergeChangeIndex(id, string(raw), rows)
	if err != nil {
		return err
	}
	if updated == string(raw) {
		return nil
	}
	if name != path {
		return knowledge.ErrRegistry
	}
	return patch(out, path, string(raw), updated, info == nil)
}

// Full context makes a concurrent edit fail Git's apply check. Retain every
// original line including human notes and existing change summaries.
func patch(out io.Writer, path, old, next string, create bool) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", path, path)
	if create {
		b.WriteString("new file mode 100644\n--- /dev/null\n")
	} else {
		fmt.Fprintf(&b, "--- a/%s\n", path)
	}
	fmt.Fprintf(&b, "+++ b/%s\n", path)
	count := func(s string) int {
		if s == "" {
			return 0
		}
		return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
	}
	start := 1
	if old == "" {
		start = 0
	}
	fmt.Fprintf(&b, "@@ -%d,%d +1,%d @@\n", start, count(old), count(next))
	for _, pair := range [][2]string{{"-", old}, {"+", next}} {
		if pair[1] == "" {
			continue
		}
		for _, line := range strings.Split(strings.TrimSuffix(pair[1], "\n"), "\n") {
			fmt.Fprintln(&b, pair[0]+line)
		}
		if !strings.HasSuffix(pair[1], "\n") {
			b.WriteString("\\ No newline at end of file\n")
		}
	}
	_, err := io.Copy(out, &b)
	return err
}
