package search

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Yeeef/pm/internal/item"
	"github.com/Yeeef/pm/internal/records"
	"github.com/Yeeef/pm/internal/store"
)

// Index is the analysis of the records and the items the last search ran over, kept so that the next one analyzes
// only what changed since: the in-memory index of the search-index design page's stage 3, which the pm service holds.
// A record's parse and analysis are kept by its path while its text is the same, an item's by its id while its
// texts are; a search drops what its corpus no longer holds. What the rest of the corpus gives a unit (its record's name
// in its address, its project, an item's date and state) is placed again at every search, so an Index answers what
// Run answers over the same records, items and dates. It is not safe for concurrent use.
type Index struct {
	recs  map[string]*indexedRecord // by path
	of    map[*records.Record]*analysis
	items map[string]*indexedItem // by id
}

type indexedRecord struct {
	text string
	rec  *records.Record
	a    *analysis
}

type indexedItem struct {
	typ                         item.Type
	title, description, closing string
	a                           *analysis
}

// Records is the records of root whose texts are texts (by path, as records.Texts gives them), as records.ParseAll
// parses them, the first error included; a record whose path and text the index holds is not parsed again.
func (ix *Index) Records(root string, texts map[string]string) ([]*records.Record, error) {
	paths := make([]string, 0, len(texts))
	for p := range texts {
		paths = append(paths, p)
	}
	records.SortPaths(paths)
	next, of := map[string]*indexedRecord{}, map[*records.Record]*analysis{}
	out := make([]*records.Record, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(root, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("%s is not under %s", p, root)
		}
		rel = strings.TrimSuffix(filepath.ToSlash(rel), ".md")
		e := ix.recs[p]
		if e == nil || e.text != texts[p] {
			rec, err := records.Parse(p, rel, texts[p])
			if err != nil {
				return nil, err
			}
			e = &indexedRecord{texts[p], rec, analyzeRecord(rec)}
		}
		next[p], of[e.rec] = e, e.a
		out = append(out, e.rec)
	}
	ix.recs, ix.of = next, of
	return out, nil
}

// Run is Run's output, from the analyses the index holds for the records Records gave and for the items whose texts
// it holds; it analyzes the rest and keeps the items' analyses for the next search.
func (ix *Index) Run(q Query, recs []*records.Record, items []item.Item, dates map[string]store.Dates) (string, error) {
	q, err := resolve(q, recs)
	if err != nil {
		return "", err
	}
	next := map[string]*indexedItem{}
	recA := func(rec *records.Record) *analysis {
		if a := ix.of[rec]; a != nil {
			return a
		}
		return analyzeRecord(rec)
	}
	itemA := func(it *item.Item) *analysis {
		e := ix.items[it.ID]
		if e == nil || e.typ != it.Type || e.title != it.Title || e.description != it.Description ||
			e.closing != it.CloseReason {
			e = &indexedItem{it.Type, it.Title, it.Description, it.CloseReason, analyzeItem(it)}
		}
		next[it.ID] = e
		return e.a
	}
	docs := place(recs, recA, items, itemA, dates)
	ix.items = next
	return Format(q, rank(docs, q)), nil
}
