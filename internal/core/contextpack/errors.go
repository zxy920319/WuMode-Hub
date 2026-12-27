package contextpack

type Problem struct {
	Schema           string `json:"schema"`
	Status           string `json:"status"`
	Code             string `json:"code"`
	Retryable        bool   `json:"retryable"`
	Action           string `json:"action"`
	RequiredUnits    int    `json:"required_units,omitempty"`
	PointerAvailable bool   `json:"pointer_available,omitempty"`
}

func (p *Problem) Error() string { return p.Code }
func Fail(code string) *Problem {
	p := &Problem{Schema: Schema, Status: "blocked", Code: code, Action: "review_sources"}
	switch code {
	case "access_denied":
		p.Action = "check_access"
	case "source_changed", "source_unavailable":
		p.Retryable = true
		p.Action = "refresh"
	case "budget_required":
		p.Action = "increase_budget"
	case "invalid_input":
		p.Action = "check_request"
	case "unsupported_mode", "unsupported_version":
		p.Action = "use_context"
	case "baseline_required":
		p.Action = "request_full"
	case "required_unavailable", "source_conflict", "publication_invalid", "envelope_limit":
	default:
		p.Code = "required_unavailable"
	}
	return p
}
