package main

import (
	"errors"
	"strings"
	"testing"
)

func TestOfflineImageStores(t *testing.T) {
	id := func(s string) string { return "sha256:" + strings.Repeat(s, 64) }
	for _, messaging := range []bool{false, true} {
		k := kit{Arch: "amd64", Core: id("1"), Postgres: id("2"), Messaging: messaging, ImageManifests: map[string]string{id("1"): id("a"), id("2"): id("b")}}
		if messaging {
			k.Messenger, k.Broker = id("3"), id("4")
			k.ImageManifests[k.Messenger], k.ImageManifests[k.Broker] = id("c"), id("d")
		}
		if !k.validImageIDs() {
			t.Fatal("valid digest mapping refused")
		}
		inspect := func(want kit, arch string) func(string) (string, error) {
			return func(d string) (string, error) {
				for _, expected := range want.imageIDs() {
					if d == expected {
						return d + " linux/" + arch, nil
					}
				}
				return "", errors.New("image not found")
			}
		}
		record := func(want kit) instance {
			return instance{Core: want.Core, Postgres: want.Postgres, Messaging: messaging, Messenger: want.Messenger, Broker: want.Broker}
		}
		for _, store := range []kit{k, k.manifestIDs()} {
			got, err := k.resolveImages(inspect(store, k.Arch))
			if err != nil || !k.matches(record(got)) || !got.matches(record(store)) {
				t.Fatal("failed to resolve", err)
			}
			if _, err = k.resolveImages(inspect(store, "arm64")); err == nil {
				t.Fatal("wrong platform")
			}
		}
		mixed := k
		mixed.Core = id("a")
		if _, err := k.resolveImages(inspect(mixed, k.Arch)); err == nil || k.matches(record(mixed)) {
			t.Fatal("mixed IDs accepted")
		}
		if _, err := k.resolveImages(func(string) (string, error) { return k.Core + " linux/amd64", nil }); err == nil {
			t.Fatal("mismatched inspect response")
		}
		old := k
		old.ImageManifests = nil
		if !old.validImageIDs() || old.matches(record(k.manifestIDs())) {
			t.Fatal("legacy identity")
		}
		if _, err := old.resolveImages(inspect(k, k.Arch)); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"", "image:latest", k.Postgres, id("b")} {
			k.ImageManifests[k.Core] = bad
			if k.validImageIDs() {
				t.Fatal("invalid mapping", bad)
			}
		}
		delete(k.ImageManifests, k.Core)
		if k.validImageIDs() {
			t.Fatal("incomplete mapping")
		}
	}
}
