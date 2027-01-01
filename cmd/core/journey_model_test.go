package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Only synthetic fixture text goes to the local model. Never forward a Hub
// response, access material or a user-selected endpoint.
func journeyAnswer(t *testing.T, prompt string) map[string]int {
	t.Helper()
	model := os.Getenv("WUMODE_JOURNEY_MODEL")
	if model == "" || strings.Contains(strings.ToLower(model), "cloud") {
		t.Fatal("select a locally installed Ollama model")
	}
	body, err := json.Marshal(map[string]any{
		"model": model, "stream": false, "think": false, "format": "json",
		"messages": []map[string]string{{"role": "user", "content": prompt}},
		"options":  map[string]int{"temperature": 0, "num_predict": 1200},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), "POST", "http://127.0.0.1:11434/api/chat", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var reply struct {
		Done    bool
		Message struct{ Content string }
	}
	var result map[string]int
	if r.StatusCode != 200 || json.NewDecoder(r.Body).Decode(&reply) != nil || !reply.Done || json.Unmarshal([]byte(reply.Message.Content), &result) != nil {
		t.Fatalf("invalid local model response, HTTP %d", r.StatusCode)
	}
	return result
}
