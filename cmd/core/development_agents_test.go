package main

import (
	"slices"
	"testing"
)

func TestDevelopmentGrantVersions(t *testing.T) {
	for _, test := range []struct {
		name         string
		version      int64
		development  bool
		grants, want []string
		ok           bool
	}{
		{"review only", 1, false, nil, nil, true},
		{"legacy", 1, true, nil, []string{"codex"}, true},
		{"mixed protocol", 1, true, []string{"grok"}, nil, false},
		{"empty grants", 2, true, []string{}, nil, true},
		{"no grants", 2, true, nil, nil, true},
		{"one approved tool", 2, true, []string{"agy"}, []string{"agy"}, true},
		{"multiple", 2, true, []string{"codex", "codebuddy"}, []string{"codex", "codebuddy"}, true},
		{"unrecognized", 2, true, []string{"other"}, nil, false},
		{"duplicate", 2, true, []string{"dsh", "dsh"}, nil, false},
		{"review does not authorize edits", 2, false, []string{"codex"}, nil, false},
		{"unknown future version", 3, true, nil, nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, ok := developmentAgents(assistantInput{Version: test.version, Development: test.development, DevelopmentAgents: test.grants, Capabilities: []string{"ticket.review"}})
			if ok != test.ok || !slices.Equal(got, test.want) {
				t.Fatalf("agents=%v ok=%t", got, ok)
			}
		})
	}
}
