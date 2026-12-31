package main

import (
	"encoding/json"
	"strings"
)

type businessTask struct {
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input,omitempty"`
}
type businessRule struct {
	target string
	write  bool
}

var businessRules = func() map[string]businessRule {
	m := map[string]businessRule{}
	add := func(target string, write bool, keys string) {
		for _, key := range strings.Fields(keys) {
			m[key] = businessRule{target, write}
		}
	}
	add("workspace", false, "home.health pending.list assistant.presence calendar.personal.agenda")
	add("project", false, "reviews.list reviews.get workspace.records workspace.archives workspace.retro_list workspace.retro_get workspace.project_get workspace.changes workspace.timeline board.properties board.launch board.stream assistant.list assistant.history assistant.project-summary assistant.projectHealth assistant.projectHealth.record assistant.projectHealth.repository assistant.projectHealth.manual assistant.projectHealth.hook assistant.projectHealth.development")
	add("project", true, "calendar.personal.due board.save_properties workspace.archive_file workspace.fact workspace.sync workspace.import workspace.annotate workspace.record workspace.retro workspace.project assistant.cancelDevelopment assistant.answerDevelopment assistant.controlDevelopment workspace.bind assistant.develop assistant.review")
	add("workspace", true, "calendar.personal.create calendar.personal.edit calendar.personal.delete calendar.personal.move calendar.personal.complete calendar.personal.skip calendar.personal.reopen calendar.personal.future calendar.personal.rename calendar.personal.remind calendar.personal.notify")
	add("project", false, "workspace.pull_links")
	add("workspace", true, "deck.receiver")
	add("project", true, "workspace.link_pull workspace.recheck_pulls")
	return m
}()

func addBusinessOperations(ops map[string]businessOperation, enabled bool) {
	for key, rule := range businessRules {
		op := businessOperation{Status: "conditional", Entry: "manage business " + key, Target: rule.target, Reason: "check_target", Next: "Check target, input, and current version before submitting."}
		if !enabled {
			op.Status, op.Reason, op.Next = "denied", "business_access_required", "Check workspace business access for this Agent and device."
		}
		ops[key] = op
	}
}
