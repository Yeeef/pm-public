package search

import (
	"maps"
	"path"
	"strings"
	"testing"

	"github.com/Yeeef/pm/internal/item"
	"github.com/Yeeef/pm/internal/records"
)

// indexQueries cover any-term ranking, a kind filter, a project filter and a phrase.
var indexQueries = []Query{
	{Terms: []string{"lexer"}, N: 10},
	{Terms: []string{"lexer", "library", "maintained"}, N: 3},
	{Terms: []string{"lexer"}, Kinds: []string{"task", "need", "decision"}, N: 10},
	{Terms: []string{"lexer"}, Project: "other", N: 10},
	{Terms: []string{"the lexer"}, N: 10},
}

// files is texts by rel as records.Texts gives them, by path under root.
func files(root string, texts map[string]string) map[string]string {
	out := map[string]string{}
	for rel, text := range texts {
		out[path.Join(root, rel+".md")] = text
	}
	return out
}

// scan is the reference: every record parsed and every unit built anew, then ranked, as pm search did before the
// index.
func scan(t *testing.T, root string, texts map[string]string, items []item.Item, q Query) string {
	t.Helper()
	fs := files(root, texts)
	paths := make([]string, 0, len(fs))
	for p := range fs {
		paths = append(paths, p)
	}
	records.SortPaths(paths)
	var recs []*records.Record
	for _, p := range paths {
		rel := strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".md")
		rec, err := records.Parse(p, rel, fs[p])
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, rec)
	}
	_, _, dates := demoTexts()
	q, err := resolve(q, recs)
	if err != nil {
		return "error: " + err.Error()
	}
	return Format(q, Rank(Units(recs, items, dates), q))
}

// same fails t when the index's answer to any query differs from the scan's over texts and items.
func same(t *testing.T, step string, ix *Index, texts map[string]string, items []item.Item) {
	t.Helper()
	const root = "/r"
	recs, err := ix.Records(root, files(root, texts))
	if err != nil {
		t.Fatal(err)
	}
	_, _, dates := demoTexts()
	for _, q := range indexQueries {
		got, err := ix.Run(q, recs, items, dates)
		if err != nil {
			got = "error: " + err.Error()
		}
		if want := scan(t, root, texts, items, q); got != want {
			t.Errorf("%s, query %v: the index answered\n%s\nthe scan\n%s", step, q, got, want)
		}
	}
}

// The index answers what a scan of the same records and items answers, after it is built and after each change it
// catches up on: a record edited, added and removed (a second project named like a design page renames the page's
// address), an item's text edited, its state changed, and an item added.
func TestTheIndexAnswersWhatAScanAnswersAfterEachChange(t *testing.T) {
	texts, items, _ := demoTexts()
	ix := &Index{}
	same(t, "built", ix, texts, items)
	same(t, "nothing changed", ix, texts, items)

	texts = maps.Clone(texts)
	texts["design/lexer"] = strings.Replace(texts["design/lexer"], "A lexer token.", "A lexer token, maintained.", 1)
	same(t, "a record edited", ix, texts, items)

	texts["projects/lexer"] = "---\ntype: project\ntitle: Lexer project\nbead: r\n---\n\n## Goal\n\nThe lexer, " +
		"its library.\n"
	items = append(items, item.Item{ID: "r", Type: item.Project, Title: "Lexer project", Status: item.Open})
	same(t, "a project record added, named as the design page", ix, texts, items)

	delete(texts, "projects/other")
	same(t, "a record removed", ix, texts, items)

	items = append([]item.Item(nil), items...)
	for i := range items {
		switch items[i].ID {
		case "s1.2":
			items[i].Title = "Pick a lexer library"
		case "s1.1":
			items[i].Status, items[i].Resolution = item.Open, ""
		}
	}
	same(t, "an item's text and another's state changed", ix, texts, items)

	items = append(items, item.Item{ID: "s1.3", Type: item.Task, Parent: "s1", Title: "Lexer tests",
		Status: item.Open})
	same(t, "an item added", ix, texts, items)
}

// A record that does not parse fails the search as the scan's read fails, naming the record.
func TestTheIndexRefusesARecordThatDoesNotParse(t *testing.T) {
	ix := &Index{}
	_, err := ix.Records("/r", map[string]string{"/r/docs/bad.md": "no header"})
	if err == nil || !strings.Contains(err.Error(), "docs/bad") {
		t.Errorf("got %v", err)
	}
}
