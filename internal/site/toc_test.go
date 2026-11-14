package site

import (
	"testing"

	"github.com/yuin/goldmark/text"
)

func TestTOC(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"no heading", "Text only.\n", ""},
		{"one heading", "## Only\n\nText.\n", ""},
		{"h3 under h2", "## 1. A\n\n### B\n\n## C\n",
			`<nav class="toc"><p class="cap">CONTENTS</p><ol><li><a href="#1-a">A</a><ul><li><a href="#b">B</a></li></ul></li><li><a href="#c">C</a></li></ol></nav>`},
		{"h3 before any h2", "### X\n\n## Y\n\n### Z\n",
			`<nav class="toc"><p class="cap">CONTENTS</p><ol><li><a href="#x">X</a></li><li><a href="#y">Y</a><ul><li><a href="#z">Z</a></li></ul></li></ol></nav>`},
	}
	for _, c := range cases {
		source := []byte(c.body)
		doc := recordMD(&ctx{}).Parser().Parse(text.NewReader(source))
		if got := toc(doc, source); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
