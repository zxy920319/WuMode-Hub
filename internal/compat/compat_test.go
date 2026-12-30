package compat

import (
	"net/http/httptest"
	"testing"
)

func TestOnlyOneCurrentHeader(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Witchup-Version", "1")
	if SingleHeader(r, VersionHeader, "1") {
		t.Fatal("retired header accepted")
	}
	r.Header.Set(VersionHeader, "1")
	if !SingleHeader(r, VersionHeader, "1") {
		t.Fatal("current header rejected")
	}
	r.Header.Add(VersionHeader, "1")
	if SingleHeader(r, VersionHeader, "1") {
		t.Fatal("duplicate accepted")
	}
}
