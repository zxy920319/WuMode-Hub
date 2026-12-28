package main

// Review model access never implies permission to edit files. Version 1
// clients only asked for Codex. Version 2 must name each development grant.
func developmentAgents(in assistantInput) ([]string, bool) {
	agents := []string{}
	if in.Version == 1 {
		if in.DevelopmentAgents != nil {
			return nil, false
		}
		if in.Development {
			return []string{"codex"}, true
		}
		return agents, true
	}
	if in.Version != 2 || len(in.DevelopmentAgents) > 5 || (!in.Development && len(in.DevelopmentAgents) > 0) {
		return nil, false
	}
	seen := map[string]bool{}
	for _, a := range in.DevelopmentAgents {
		switch a {
		case "codex", "dsh", "agy", "grok", "codebuddy":
		default:
			return nil, false
		}
		if seen[a] {
			return nil, false
		}
		seen[a] = true
		agents = append(agents, a)
	}
	return agents, true
}
