package main

import (
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

func TestMemoryBlobURL(t *testing.T) {
	remote := repository.Remote{ID: 42, FullName: "example-team/independent-library"}
	sha := strings.Repeat("a", 40)
	want := "https://github.com/example-team/independent-library/blob/" + sha + "/data/a%20%23%3F%25.md"
	if got := memoryBlobURL(remote, sha, "data/a #?%.md"); got != want {
		t.Fatal(got)
	}
	for _, file := range []string{"", ".", "/abs", "data/../secret", "a\\b"} {
		if memoryBlobURL(remote, sha, file) != "" {
			t.Fatal(file)
		}
	}
	if memoryBlobURL(repository.Remote{}, sha, "ok") != "" || memoryBlobURL(remote, "main", "ok") != "" {
		t.Fatal("expected pinned, verified source only")
	}
}
