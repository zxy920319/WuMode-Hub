package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
)

func testApplyLesson(t *testing.T, run func(uuid.UUID, uuid.UUID, string, map[string]any, string, bool) []byte, p, outside, author, reader uuid.UUID) {
	t.Helper()
	type fields = map[string]any
	id := uuid.New()
	const scope = "Only critical items use this rule."
	save := fields{"Action": "save", "Decision": "explicit", "ID": id, "Category": "lesson", "Title": "Restock priority", "Context": scope, "Evidence": "inventory-test-187"}
	var previous string
	for i, target := range []int{12, 16} {
		save["Revision"], save["RequestID"], save["Body"] = i, uuid.New(), fmt.Sprintf("Raise target stock to %d units.", target)
		run(p, author, "work", save, "searchable", true)
		var list struct{ Items []lessonVersion }
		raw := run(p, reader, "work", fields{"Action": "lessons", "Query": "Restock priority"}, "inventory-test-187", true)
		if json.Unmarshal(raw, &list) != nil || len(list.Items) != 1 {
			t.Fatal("expected one effective rule")
		}
		lesson := list.Items[0]
		if lesson.ID != id || lesson.Revision != int64(i+1) || lesson.Context != scope || lesson.Body != save["Body"] || lesson.Evidence != save["Evidence"] || len(lesson.Commit) != 40 || lesson.Commit == previous {
			t.Fatal("wrong rule, scope or source revision")
		}
		previous = lesson.Commit
		feedback := fields{"Action": "feedback", "ID": id, "Revision": lesson.Revision, "Commit": lesson.Commit, "Decision": "adopt", "Event": uuid.New()}
		feedback["RequestID"] = uuid.New()
		run(outside, reader, "work", feedback, "404", false)
		if os.Getenv("WUMODE_JOURNEY_MODEL") != "" {
			answer := journeyAnswer(t, "Default target stock is 10 units per item. One critical and one normal item each have 8 units in stock. Apply the following exception: "+lesson.Context+" "+lesson.Body+" Return the number of additional units to buy (target minus stock) as JSON integers critical and normal.")
			if len(answer) != 2 || answer["critical"] != target-8 || answer["normal"] != 2 {
				t.Fatalf("revision %d: unexpected order %v", lesson.Revision, answer)
			}
			feedback["Evidence"] = fmt.Sprintf("critical=%d normal=%d", answer["critical"], answer["normal"])
			feedback["RequestID"] = uuid.New()
			run(p, reader, "work", feedback, "recorded", true)
			t.Logf("applied revision %d: %s", lesson.Revision, feedback["Evidence"])
		}
	}
	history := run(p, reader, "work", fields{"Action": "history", "ID": id}, "12 units", true)
	if !bytes.Contains(history, []byte("16 units")) {
		t.Fatal("lost revised rule")
	}
	hidden := run(outside, reader, "search", fields{"query": "Restock priority"}, "snapshot", true)
	// All projects see the same repository snapshot. Only returned references
	// and documents can identify a project lesson.
	var response struct{ Hits []json.RawMessage }
	if json.Unmarshal(hidden, &response) != nil || response.Hits == nil || len(response.Hits) != 0 {
		t.Fatal("private lesson returned in another project")
	}
	run(outside, reader, "work", fields{"Action": "lessons", "ID": id, "Shared": true}, `"Items":[]`, true)
}
