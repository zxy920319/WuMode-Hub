package postgres

import "testing"

func TestVerificationKeepsRequiredAndOrdering(t *testing.T) {
	row := map[string]any{"text": "same", "required": false}
	got := map[string]any{"acceptance": []any{row}, "parent_id": nil}
	want := map[string]any{"acceptance": []any{"same"}, "parent_id": nil}
	if d := compareFields(want, got); len(d) != 1 || d[0] != "acceptance" {
		t.Fatalf("relaxed criterion: %v", d)
	}
	row["required"] = true
	if d := compareFields(want, got); len(d) != 0 {
		t.Fatal(d)
	}
	want["acceptance"] = []any{map[string]any{"text": "same", "required": true, "verification": "human"}}
	if d := compareFields(want, got); len(d) != 1 {
		t.Fatal("missing verification was accepted")
	}
}
