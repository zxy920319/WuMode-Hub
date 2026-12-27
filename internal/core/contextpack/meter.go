package contextpack

import "unicode/utf8"

func render(blocks []Block, format string) (any, int) {
	if format == "json" {
		raw := RenderJSON(blocks)
		return raw, utf8.RuneCount(raw)
	}
	text := RenderMarkdown(blocks)
	return text, utf8.RuneCountInString(text)
}
