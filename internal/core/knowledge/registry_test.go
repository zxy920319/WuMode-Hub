package knowledge

import (
	"os"
	"strings"
	"testing"
)

const demoID = "af201163-b825-4eb6-995d-6549da040118"
const projectList = `projects:
- project_id: ` + demoID + `
  slug: demo
  spaces: [one, two]
  includes: ['reference:shared']
  repositories:
  - https://github.com/example/demo
  - repository_id: "42"
    name: example/other
    branch: main
`
const spaceList = `spaces: [{id: one, name: First}, {id: two, name: Second}]`

func known(id string) bool { return id == demoID }

func TestRegistry(t *testing.T) {
	r, err := ReadRegistry([]byte(projectList), []byte(spaceList), known)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Projects[r.Slugs["demo"]]
	if len(p.Spaces) != 2 || len(p.Includes) != 1 || p.Repositories[0].ID != "" || p.Repositories[0].URL == "" || p.Repositories[1].ID != "42" {
		t.Fatal(p)
	}
	if r.ValidateIncludes(nil) == nil || r.ValidateIncludes(map[string]bool{"reference:shared": true}) != nil {
		t.Fatal("explicit reference")
	}
	minimal := "projects: [{project_id: " + demoID + ", slug: demo}]"
	r, err = ReadRegistry([]byte(minimal), []byte("spaces: []"), known)
	if err != nil || len(r.Projects[demoID].Spaces) != 0 {
		t.Fatal(err)
	}
}
func TestRegistryAcceptsAndIndexesAliases(t *testing.T) {
	projects := `projects:
- project_id: ` + demoID + `
  slug: wumode-demo
  aliases: [demo, old-demo]
  spaces: [wumode]
`
	spaces := `spaces:
- id: wumode
  aliases: [other-space]
  name: WuMode
`
	r, err := ReadRegistry([]byte(projects), []byte(spaces), known)
	if err != nil {
		t.Fatal(err)
	}
	if r.Slugs["wumode-demo"] != demoID || r.Slugs["demo"] != demoID || r.Slugs["old-demo"] != demoID {
		t.Fatal("project aliases were not indexed")
	}
	if r.SpaceAliases["other-space"] != "wumode" || r.Projects[demoID].Aliases[1] != "old-demo" {
		t.Fatal("registry aliases were not retained")
	}
	for name, pair := range map[string][2]string{
		"project alias equals current slug":      {strings.Replace(projects, "aliases: [demo, old-demo]", "aliases: [wumode-demo]", 1), spaces},
		"project alias duplicates another alias": {strings.Replace(projects, "aliases: [demo, old-demo]", "aliases: [demo, demo]", 1), spaces},
		"space alias equals current id":          {projects, strings.Replace(spaces, "aliases: [other-space]", "aliases: [wumode]", 1)},
		"space alias duplicates another alias":   {projects, strings.Replace(spaces, "aliases: [other-space]", "aliases: [other-space, other-space]", 1)},
	} {
		if r, err := ReadRegistry([]byte(pair[0]), []byte(pair[1]), known); err == nil || r != nil {
			t.Errorf("accepted %s", name)
		}
	}
}
func TestRegistryFailures(t *testing.T) {
	for _, pair := range [][2]string{
		{"one, two", "one, one"}, {"one, two", "one, three"}, {"demo\n  spaces", "demo\n  slug: other\n  spaces"},
		{"'reference:shared'", "doc, doc"}, {demoID, "bad"}, {demoID, "af201163-b825-4eb6-995d-6549da040119"},
		{"https://github.com/", "https://other.invalid/"}, {"branch: main", "branch: ../main"},
		{"slug: demo", "slug: &x demo\n  name: *x"}, {"repository_id: \"42\"", "repository_id: \"-1\""},
	} {
		input := strings.Replace(projectList, pair[0], pair[1], 1)
		if r, err := ReadRegistry([]byte(input), []byte(spaceList), known); err == nil || r != nil {
			t.Errorf("accepted %v", pair)
		}
	}
	for _, raw := range []string{"spaces: []\n---\nspaces: []", strings.Replace(spaceList, "id: two", "id: one", 1)} {
		if _, err := ReadRegistry([]byte(projectList), []byte(raw), known); err == nil {
			t.Fatal(raw)
		}
	}
}

func TestRegistryPinnedFixture(t *testing.T) {
	path := os.Getenv("MI_REGISTRY_FIXTURE")
	if path == "" {
		t.Skip("optional upstream checkout")
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(path + "/" + name + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	r, err := ReadRegistry(read("projects"), read("spaces"), func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Projects) != 7 || len(r.Spaces) != 1 || r.Slugs["wumode-home"] == "" {
		t.Fatal("unexpected baseline")
	}
	for _, p := range r.Projects {
		if p.Slug == "wumode-home" {
			if len(p.Spaces)+len(p.Includes) != 0 {
				t.Fatal("Home inherited shared content")
			}
		} else if len(p.Spaces) != 1 || p.Spaces[0] != "wumode" {
			t.Fatal(p.Slug)
		}
	}
}
