package compat

import "net/http"

const (
	VersionHeader   = "WuMode-Version"
	NativeHeader    = "WuMode-Native"
	TicketKeyHeader = "WuMode-Ticket-Key"
	ProjectHeader   = "X-WuMode-Project"
	EntryHeader     = "X-WuMode-Entry"
)

// Reject ambiguous headers even if the supplied values agree.
func SingleHeader(r *http.Request, name, want string) bool {
	values := r.Header.Values(name)
	return len(values) == 1 && values[0] == want
}
