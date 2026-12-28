package fulfillment

// CompletionGap only covers development closure. Outcome checks independently
// verify any runtime criterion and the Git gate still verifies every merge.
func (p Plan) CompletionGap() string {
	if p.Abandoned {
		return "cancel abandoned work"
	}
	for name, u := range p.Units {
		if u.Required && u.Pending() {
			return name + ": required delivery " + u.Stage + " " + u.Next
		}
	}
	return ""
}

// ReviewRelease is also used by clients that do not have a Plan yet. Empty
// targets and a Git-only proof do not constitute a release exception.
func (p Plan) ReviewRelease(inUse bool) (bool, string) {
	if p.Exclusion != "" && p.Verified && p.Exclusion == p.MergeVersion {
		return false, "owner_no_release"
	}
	configured := false
	for _, u := range p.Units {
		if len(u.Target.Sequence()) == 0 {
			continue
		}
		configured = true
		if u.Pending() {
			return true, "await_batch"
		}
	}
	if !configured && inUse {
		return true, "confirm_target"
	}
	if !configured {
		return false, "development"
	}
	return false, "recorded"
}

// Protect the current authorization boundary on writes, without making old
// ledger entries impossible to replay. Editing the subject is not approval.
func (p Plan) ProtectTargets(c Change, live bool) bool {
	if c.Action != "plan" {
		return true
	}
	for name, old := range p.Units {
		target, ok := c.Targets[name]
		if old.Required || live && len(old.Target.Sequence()) > 0 || old.Release != "" {
			if !ok || !old.Target.same(target) {
				return false
			}
		}
	}
	return true
}
