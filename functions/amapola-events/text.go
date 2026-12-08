package handler

import (
	"html"
	"regexp"
	"strings"
)

var (
	listItem = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	anyTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	breakTag = regexp.MustCompile(`(?is)<br\s*/?>`)
)

// DescriptionItems extracts the <li> entries from the HTML description used by
// the distribution events. Google wraps the contents in <ul><li>…</li></ul>
// and may nest <span> tags or insert <br>.
func DescriptionItems(s string) []string {
	items := make([]string, 0, 4)
	for _, m := range listItem.FindAllStringSubmatch(s, -1) {
		text := breakTag.ReplaceAllString(m[1], "\n")
		text = anyTag.ReplaceAllString(text, "")
		text = html.UnescapeString(text)
		for _, line := range strings.Split(text, "\n") {
			line = strings.Join(strings.Fields(line), " ")
			if line != "" {
				items = append(items, line)
			}
		}
	}
	return items
}
