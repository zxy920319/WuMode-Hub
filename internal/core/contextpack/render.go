package contextpack

import (
	"encoding/json"
	"strings"
	"unicode"
)

var escape = strings.NewReplacer("\\", "\\\\", "&", "&amp;", "<", "&lt;", ">", "&gt;", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "~", "\\~", "|", "\\|", "!", "\\!", "\x60", "\\\x60", ":", "&#58;", "@", "&#64;")

func literal(s string) string {
	return escape.Replace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, s))
}
func renderLine(b Block) string {
	if b.Kind == "handoff" {
		return "• [" + literal(b.ID) + "] " + literal(b.Text)
	}
	label := map[string]string{"reported": "自报", "policy": "规则", "requirement": "要求", "verified": "已核验", "background": "仅作资料", "suggestion": "建议"}[b.Authority]
	if b.State != "" {
		label += " · " + literal(b.State)
	}
	return "• " + label + " [" + literal(b.ID) + "] " + literal(b.Text)
}

// Block IDs are the short source labels. Result.Sources supplies the
// authorized references and the JSON renderer retains the full mapping.
func RenderMarkdown(blocks []Block) string {
	lines := make([]string, len(blocks))
	for i, b := range blocks {
		lines[i] = renderLine(b)
	}
	return strings.Join(lines, "\n")
}
func RenderJSON(blocks []Block) json.RawMessage {
	raw, _ := json.Marshal(blocks)
	return raw
}
