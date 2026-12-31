package main

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type identityReply string

func (body identityReply) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Query().Get("addr") != "100.64.1.1:1234" {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

const ownerReply = `{"Node":{"User":123,"Addresses":["100.64.1.1/32"]},"UserProfile":{"ID":123}}`

func tailRequest(s *ownerServer, path, method string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, s.origin+path, nil)
	r.URL.Scheme = ""
	r.URL.Host = ""
	r.RemoteAddr = "100.64.1.1:1234"
	r.TLS = &tls.ConnectionState{}
	r.Header.Set("Origin", s.origin)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Sec-Fetch-Dest", "empty")
	r.Header.Set("Tailscale-User-Login", "spoof@example.invalid")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func TestTailnetBoundary(t *testing.T) {
	for _, bad := range []string{"", "0", " 123", "-1", "0123"} {
		if _, err := newTailnetOwner(bad); err == nil {
			t.Fatal("invalid id")
		}
	}
	s := &ownerServer{host: "core.test", origin: "https://core.test"}
	s.tailnet, _ = newTailnetOwner("123")
	for _, bad := range []string{"{}", "invalid", strings.ReplaceAll(ownerReply, "123", "124"), strings.Replace(ownerReply, "1.1/32", "1.2/32", 1), strings.Replace(ownerReply, "1.1/32", "1.1/24", 1), strings.Replace(ownerReply, "123,", `123,"Tags":["tag:server"],`, 1), strings.Replace(ownerReply, "123,", `123,"Expired":true,`, 1)} {
		s.tailnet.client.Transport = identityReply(bad)
		if tailRequest(s, "/owner/", "GET", nil).Code != 403 {
			t.Fatal("accepted invalid identity")
		}
	}
	s.tailnet.client.Transport = identityReply(ownerReply)
	w := tailRequest(s, "/owner/", "GET", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "Owner password") || !strings.Contains(w.Body.String(), "Browser sessions") {
		t.Fatal("unexpected owner UI")
	}
	if tailRequest(s, "/owner/login", "POST", nil).Code != 404 {
		t.Fatal("password route active")
	}
}
func testTailnetSession(t *testing.T, server *ownerServer) {
	s, err := ownerHandler(server.store, server.origin, "")
	if err != nil {
		t.Fatal(err)
	}
	s.tailnet, _ = newTailnetOwner("123")
	s.tailnet.client.Transport = identityReply(ownerReply)
	w := tailRequest(s, "/owner/sessions", "GET", nil)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatalf("auto sign-in %d", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie security")
	}
	if next := tailRequest(s, "/owner/sessions", "GET", cookie); next.Code != 200 || len(next.Result().Cookies()) != 1 || next.Result().Cookies()[0].Value != cookie.Value || cookie.MaxAge <= 0 {
		t.Fatal("session not reused")
	}
	ended := *cookie
	ended.Value = "signed-out"
	if tailRequest(s, "/owner/sessions", "GET", &ended).Code != 401 {
		t.Fatal("silently signed in after logout")
	}
	if tailRequest(s, "/owner/revoke", "POST", cookie).Code != 403 {
		t.Fatal("CSRF")
	}
	s.tailnet.client.Transport = identityReply(strings.ReplaceAll(ownerReply, "123", "456"))
	if tailRequest(s, "/owner/sessions", "GET", cookie).Code != 403 {
		t.Fatal("cookie bypassed identity")
	}
}
