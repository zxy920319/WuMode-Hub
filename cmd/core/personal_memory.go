package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type personalRequest struct {
	Action                       string
	Context, Origin              string
	ID, RequestID                uuid.UUID
	Revision                     int64
	Category, Title, Body, Query string
	Disabled                     bool
	Offset                       int
}

func (in personalRequest) valid() bool {
	if strings.ContainsRune(in.Title+in.Body+in.Query+in.Context+in.Origin, 0) || len(in.Context) > 1024 || len(in.Origin) > 1024 {
		return false
	}
	switch in.Action {
	case "list", "history":
		return in.Offset >= 0 && in.Offset%25 == 0 && in.RequestID == uuid.Nil &&
			in.Revision == 0 && in.Category == "" && in.Title == "" && in.Body == "" &&
			(in.Action == "list" && in.ID == uuid.Nil && utf8.RuneCountInString(in.Query) <= 200 ||
				in.Action == "history" && in.ID != uuid.Nil && in.Query == "" && !in.Disabled)
	case "save":
		return in.ID != uuid.Nil && in.RequestID != uuid.Nil && in.Offset == 0 && in.Query == "" &&
			in.Revision >= 0 && in.Revision < 1<<53-1 &&
			(in.Category == "preference" || in.Category == "habit" || in.Category == "goal" || in.Category == "note") &&
			strings.TrimSpace(in.Title) != "" && utf8.RuneCountInString(in.Title) <= 200 &&
			strings.TrimSpace(in.Body) != "" && utf8.RuneCountInString(in.Body) <= 16384
	}
	return false
}

func (s *ownerServer) personalMemory(w http.ResponseWriter, r *http.Request, session uuid.UUID) {
	var in memoryCommand
	if !readLimited(w, r, &in, 2<<20) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.memoryWork(w, r, in, workCaller{owner: true, session: session, actor: s.store.Workspace, project: in.Project}, nil)
}
