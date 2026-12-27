package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func TestPublicPRVerification(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	calls := 0
	http.DefaultTransport = mergeFixture{before: func() { calls++ }}
	project := repository.Remote{ID: 42, FullName: "team/demo"}
	const link = "https://github.com/team/tool/pull/31"
	hop := remote.Hop{PR: 31, Head: strings.Repeat("a", 40), Result: strings.Repeat("d", 40), Target: "main"}
	check := func(url, branch string, hops ...remote.Hop) error {
		return verifyPublicPR(context.Background(), project, branch, url, hops)
	}
	for _, url := range []string{"https://github.com/team/demo/pull/31", "https://github.com/stranger/tool/pull/31", link + "0", link + "?a"} {
		if check(url, "feature/demo", hop) == nil || calls != 0 {
			t.Fatal("untrusted locator", url)
		}
	}
	if check(link, "feature/demo", hop, hop) == nil || check(link, "feature/other", hop) == nil {
		t.Fatal("wrong chain or branch")
	}
	if err := check(link, "feature/demo", hop); err != nil {
		t.Fatal(err)
	}
}
