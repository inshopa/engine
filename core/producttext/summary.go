// Package producttext projects the editor's text Markdown onto plain card
// and publishing surfaces. It never writes the extracted value to the product.
package producttext

import (
	"html"
	"regexp"
	"strings"
	"unicode/utf16"
)

var (
	hidden   = regexp.MustCompile("(?is)<script\\b[^>]*>.*?</script>|<style\\b[^>]*>.*?</style>|<[^>]*>|!\\[[^\\]]*\\]\\([^)]*\\)")
	link     = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	marker   = regexp.MustCompile("(?m)^[ \\t]*(?:#{1,6}|>+|[-+*]|[0-9]+[.)])(?:[ \\t]+|$)|^```[^\\n]*|^[-=*_]{3,}$")
	emphasis = regexp.MustCompile("([*_]+)([^*_\\n]+)[*_]+")
)

func Plain(description, content string) string {
	text := strings.TrimSpace(description)
	if text == "" {
		text = hidden.ReplaceAllString(content, "")
		text = link.ReplaceAllString(text, "$1")
		text = marker.ReplaceAllString(text, "")
		text = emphasis.ReplaceAllString(text, "$2")
		text = html.UnescapeString(strings.ReplaceAll(text, "`", ""))
		text = strings.Join(strings.Fields(text), " ")
	}
	return text
}

func Card(description, content string) string {
	text := Plain(description, content)
	const limit = 180

	units, cut, space := 0, 0, 0
	for index, r := range text {
		units += utf16.RuneLen(r)
		if units > limit {
			if space > 0 {
				cut = space
			}
			return strings.TrimSpace(text[:cut]) + "…"
		}
		if units <= limit-1 {
			cut = index + len(string(r))
			if r == ' ' && units > limit*3/4 {
				space = index
			}
		}
	}
	return text
}
