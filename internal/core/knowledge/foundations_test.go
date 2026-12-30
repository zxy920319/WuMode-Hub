package knowledge

import "testing"

func TestGuideSharedOnly(t *testing.T) {
	for state, want := range map[string]string{
		"verified": "available", "unconfigured": "unconfigured",
		"not_visible": "incomplete", "index_changed": "incomplete", "unavailable": "incomplete",
	} {
		f := Foundations{Shared: &SharedReference{Status: state}}
		f.Resolve()
		if f.Status != want || len(f.Sources) != 0 {
			t.Fatalf("%s: %+v", state, f)
		}
	}
}

func TestGuideReview(t *testing.T) {
	const block = "```wumode-foundations\r\n"
	for _, s := range []string{
		block + "{}",
		block + `{"mission":"a","mission":"b"}` + "\n```",
		block + `{"mission":"a","Mission":"b"}` + "\n```",
		block + `{"extra":true}` + "\n```",
		block + "null\n```",
		block + `{"rules":[{"scope":"project","decision":"bad key","value":"x"}]}` + "\n```",
		block + "{}\n```\n" + block + "{}\n```",
	} {
		var f Foundations
		f.Add(GuideSource{}, s)
		f.Resolve()
		if f.Status != "incomplete" || len(f.Review) != 1 || f.Sources[0].Guide != nil {
			t.Fatal(s)
		}
	}
	var f Foundations
	for _, scope := range []string{"client", "server", "client"} {
		f.Add(GuideSource{}, block+`{"rules":[{"scope":"`+scope+`","decision":"proof","value":"`+scope+`"}]}`+"\r\n```")
	}
	f.Resolve()
	if len(f.Conflicts) != 0 || len(f.Review) != 0 {
		t.Fatal(f)
	}
}

func TestGuideExamplesAndMissionConflict(t *testing.T) {
	const guide = "```wumode-foundations\n{\"mission\":\"first\"}\n```"
	for _, fence := range []string{"~~~~", "````"} {
		if g, kind := parseGuide(fence + "markdown\n" + guide + "\n" + fence); g != nil || kind != "plain_text" {
			t.Fatalf("example became active: %v", g)
		}
	}
	var f Foundations
	f.Add(GuideSource{}, guide)
	f.Add(GuideSource{}, "```wumode-foundations\n{\"mission\":\"second\"}\n```")
	f.Resolve()
	if f.Status != "conflict" || len(f.Conflicts) != 1 || f.Conflicts[0].Decision != "mission" {
		t.Fatal(f)
	}
}
