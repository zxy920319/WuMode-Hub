package automation

// These hints are projections only. The command handler still checks live
// access, cursor and executor before every mutation and replay.
func (v *View) Describe(canControl, owner bool) {
	p := v.Progress
	v.Controls = nil
	v.Next = ""
	switch p.Status {
	case "succeeded", "plan_ready":
		return
	case "cancelled":
		if p.Notice != nil && (p.Notice.State == "uncertain" || p.Notice.State == "accepted") {
			v.Next = "check_receipt"
			if owner {
				v.Controls = []string{"delivery"}
			}
		}
		return
	case "waiting_confirmation":
		v.Next = "owner_confirmation"
		if owner {
			v.Controls = append(v.Controls, "confirm")
		}
	case "ready", "ready_ai":
		v.Next = "caller_next"
	case "waiting_device":
		v.Next = "connect_device"
	case "waiting_grant":
		v.Next = "authorize_or_transfer"
	case "waiting_ai":
		v.Next = "submit_step"
	case "paused":
		v.Next = "resume"
	case "needs_input":
		v.Next = "review_and_retry"
	case "queued":
		v.Next = "configure_receiver"
	case "accepted", "uncertain":
		v.Next = "check_receipt"
		if owner {
			v.Controls = append(v.Controls, "delivery")
		}
	}
	switch p.Wait {
	case "renew_grant", "grant_required", "grant_revoked", "transfer_required", "device_incompatible":
		v.Next = "authorize_or_transfer"
	case "device_offline", "device_restarted":
		v.Next = "connect_device"
	}
	if !canControl {
		return
	}
	if p.Status == "paused" {
		v.Controls = append(v.Controls, "resume")
	} else if p.Status == "needs_input" {
		if p.Wait == "missing_fields" && p.Planning != nil {
			v.Controls = append(v.Controls, "supplement")
		}
		v.Controls = append(v.Controls, "retry")
	} else if p.Status == "waiting_ai" || p.Status == "waiting_device" || p.Status == "ready" || p.Status == "ready_ai" {
		v.Controls = append(v.Controls, "pause")
	}
	v.Controls = append(v.Controls, "cancel")
}
