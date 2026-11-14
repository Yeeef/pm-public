package search

import (
	"github.com/Yeeef/pm/internal/item"
	"github.com/Yeeef/pm/internal/records"
	"github.com/Yeeef/pm/internal/store"
)

// The scan is the reference the index is held to (the search-index design page): every unit built anew from the
// records and the items, grouped into documents with their term counts counted anew, then ranked.

// Units is every unit of the records and the items. dates holds the design pages' dates by rel (store.DesignDates).
func Units(recs []*records.Record, items []item.Item, dates map[string]store.Dates) []Unit {
	var out []Unit
	for _, d := range place(recs, analyzeRecord, items, analyzeItem, dates) {
		for _, u := range d.units {
			out = append(out, *u)
		}
	}
	return out
}

// Rank is rank over the units' documents, every term count counted anew.
func Rank(units []Unit, q Query) []Hit { return rank(documents(units), q) }

// documents is the units grouped as documents, in the order of their first units, with their term counts.
func documents(units []Unit) []document {
	var out []document
	at := map[string]int{}
	for i := range units {
		u := &units[i]
		j, ok := at[u.doc]
		if !ok {
			j = len(out)
			at[u.doc] = j
			out = append(out, document{tf: counts(u.tokens[:u.lead]), n: u.lead, item: u.Kind == "task" || u.Kind == "need"})
		}
		d := &out[j]
		d.units = append(d.units, u)
		d.unitTF = append(d.unitTF, counts(u.tokens))
		for _, t := range u.tokens[u.lead:] {
			d.tf[t]++
		}
		d.n += len(u.tokens) - u.lead
	}
	return out
}
