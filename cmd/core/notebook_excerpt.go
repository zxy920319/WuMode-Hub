package main

import "github.com/google/uuid"

// Save the edited text and its provenance in the same private transaction.
// A source is neither a live reference nor a project Memory publication.
func (m *workSession) excerpt(in memoryCommand) (any, error) {
	n := in.Notebook
	in.Action = "save"
	if !in.valid() || in.Category != "note" || in.Revision != 0 || in.Disabled || n.Target == uuid.Nil || n.Revision <= 0 {
		return nil, badMemory
	}
	var found bool
	var err error
	switch n.Kind {
	case "idea":
		if n.Project != uuid.Nil {
			return nil, badMemory
		}
		err = m.tx.QueryRow(m.ctx, `SELECT true FROM ideas WHERE workspace_id=$1 AND id=$2 AND version=$3 AND data->>'status'<>'Archived' FOR SHARE`, m.ws, n.Target, n.Revision).Scan(&found)
	case "review":
		if !m.owner && m.project != n.Project {
			return nil, deniedMemory
		}
		err = m.tx.QueryRow(m.ctx, `SELECT true FROM retrospectives r JOIN projects p ON (r.workspace_id,r.project_id)=(p.workspace_id,p.id) WHERE r.workspace_id=$1 AND r.id=$2 AND r.revision=$3 AND r.project_id=$4 AND NOT p.archived FOR SHARE`, m.ws, n.Target, n.Revision, n.Project).Scan(&found)
	default:
		return nil, badMemory
	}
	if err != nil {
		return nil, err
	}
	in.Notebook = nil
	saved, err := m.personal(in)
	if err != nil {
		return nil, err
	}
	_, err = m.tx.Exec(m.ctx, `INSERT INTO notebook_sources(workspace_id,note_id,kind,target,revision,project_id) VALUES($1,$2,$3,$4,$5,$6)`, m.ws, in.ID, n.Kind, n.Target, n.Revision, uuid.NullUUID{UUID: n.Project, Valid: n.Project != uuid.Nil})
	return saved, err
}
