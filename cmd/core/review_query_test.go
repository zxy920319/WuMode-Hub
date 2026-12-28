package main

import (
	"net/http/httptest"
	"testing"
)

func TestReviewQuery(t *testing.T) {
	p := boardPath + "/workspace/reviews"
	q := "?project=11111111-1111-4111-8111-111111111111&ticket=11111111-1111-4111-8111-111111111112"
	for _, tc := range []struct {
		path, method string
		ok           bool
	}{
		{p + q, "GET", true}, {p + q, "POST", false}, {p + q + "&ticket=x", "GET", false}, {p + q + "&other=1", "GET", false}, {p + "?ticket=x", "GET", false}, {p + "/other" + q, "GET", false}, {p + q[:len(q)-1] + "x", "GET", false},
	} {
		if reviewQuery(httptest.NewRequest(tc.method, tc.path, nil)) != tc.ok {
			t.Fatal(tc)
		}
	}
}
