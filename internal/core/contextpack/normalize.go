package contextpack

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

func compareRefs(a, b SourceRef) int {
	return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.ObjectID, b.ObjectID), cmp.Compare(a.Version, b.Version), cmp.Compare(a.Locator, b.Locator))
}
func uniqueRefs(refs []SourceRef) []SourceRef {
	slices.SortFunc(refs, compareRefs)
	return slices.Compact(refs)
}

// Normalize takes ownership only of newly allocated slices. Distinct AC IDs
// must survive even when their text is identical.
func Normalize(blocks []Block) ([]Block, error) {
	byID := map[string]int{}
	texts := map[SourceRef]string{}
	out := make([]Block, 0, len(blocks))
	for _, b := range blocks {
		if b.ID == "" || strings.TrimSpace(b.Text) == "" || !utf8.ValidString(b.Text) || len(b.Refs) == 0 {
			return nil, Fail("required_unavailable")
		}
		for _, ref := range b.Refs {
			if previous, seen := texts[ref]; seen && previous != b.Text {
				return nil, Fail("source_conflict")
			}
			texts[ref] = b.Text
			if ref.Source == "" || ref.ObjectID == "" || ref.Version == "" || ref.Locator == "" {
				return nil, Fail("required_unavailable")
			}
			if (b.Authority == "policy" || b.Authority == "requirement") && ref.Source != "hub" {
				b.Authority = "background"
			}
		}
		switch b.Authority {
		case "policy", "requirement", "verified", "reported", "background", "suggestion":
		default:
			b.Authority = "background"
		}
		if i, found := byID[b.ID]; found {
			old := &out[i]
			if b.Text != old.Text || b.Group != old.Group || b.State != old.State || b.Kind != old.Kind || b.Authority != old.Authority {
				return nil, Fail("source_conflict")
			}
			old.Required = old.Required || b.Required
			old.Rank = min(old.Rank, b.Rank)
			old.Refs = append(old.Refs, b.Refs...)
			continue
		}
		byID[b.ID] = len(out)
		b.Refs = slices.Clone(b.Refs)
		out = append(out, b)
	}
	for i := range out {
		out[i].Refs = uniqueRefs(out[i].Refs)
	}
	slices.SortFunc(out, func(a, b Block) int { return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}
