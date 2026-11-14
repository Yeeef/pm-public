package search

import (
	"regexp"
	"strings"
	"time"

	"github.com/Yeeef/pm/internal/item"
	"github.com/Yeeef/pm/internal/records"
	"github.com/Yeeef/pm/internal/site"
	"github.com/Yeeef/pm/internal/store"
)

// Unit is one thing a hit points at: a record section, a decision block, a task or a need. A record's units together
// are one document, which Rank scores; an item's one unit is its document.
type Unit struct {
	Kind    string // one of Kinds
	Date    string // YYYY-MM-DD, or "-" when the store has none
	State   string // the item's state (site.State), or "-"
	Address string // what pm show --record takes (the record, then the section, shell-quoted), or the item's id
	Project string // the name of the project record it belongs to; "" for none
	Text    string // what is indexed: the record's title, the heading and the body, or an item's texts
	snips   []string
	tokens  []string
	doc     string // the document it is part of: its record's rel, or the item's id
	lead    int    // how many of tokens are its record's title, which its document counts once; 0 for an item
	section string // what Address adds after the record: "" or a space and the heading, shell-quoted; "" for an item
}

// Kinds is the kinds of unit, as --kind takes them.
var Kinds = []string{"sprint", "project", "decision", "design", "doc", "postmortem", "task", "need"}

// skipped is the sprint and project sections that are no units: Progress is generated from the work store, each
// decision block in Decisions is a unit of its own, and Design pages lists links to pages indexed themselves.
var skipped = map[string]bool{"Progress": true, "Decisions": true, "Design pages": true}

var datedName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// analysis is what a record's or an item's own text gives: its units, with every field but the ones the rest of the
// corpus gives (place), and the term counts BM25 scores its document and each unit by. It changes only with that
// text, so the index keeps it until then.
type analysis struct {
	units  []Unit
	unitTF []map[string]int
	tf     map[string]int // the document's: the record's title once, then each unit's own tokens
	n      int            // the document's length in tokens
}

// counted is a's term counts, from its units' tokens.
func (a *analysis) counted() *analysis {
	for i := range a.units {
		u := &a.units[i]
		u.tokens = Tokens(u.Text)
		if i == 0 {
			a.tf = counts(u.tokens[:u.lead])
			a.n = u.lead
		}
		for _, t := range u.tokens[u.lead:] {
			a.tf[t]++
		}
		a.n += len(u.tokens) - u.lead
		a.unitTF = append(a.unitTF, counts(u.tokens))
	}
	return a
}

// place is the documents of the records and the items, each record's then each task's and need's,
// from their analyses (recA and itemA give each one's) with the fields the rest of the corpus gives filled in: a
// record's target in each Address (its name, or its path when its name is not unique or it is a doc or a postmortem),
// its project, and the date and the state its item or the design pages' dates give it; an item's date, state, address
// and project. A record of no unit kind (a day page) has no document.
func place(recs []*records.Record, recA func(*records.Record) *analysis, items []item.Item,
	itemA func(*item.Item) *analysis, dates map[string]store.Dates) []document {
	x := records.NewItems(items)
	named := map[string]int{}       // how many sprint, project and design records have each name
	projects := map[string]string{} // a project item's id → its record's name
	for _, rec := range recs {
		if t := rec.Type(); t == "sprint" || t == "project" || t == "design" {
			named[rec.Name()]++
		}
		if rec.Type() == "project" && rec.Bead() != "" {
			projects[rec.Bead()] = rec.Name()
		}
	}
	var out []document
	add := func(a *analysis, item bool, fill func(*Unit)) {
		if len(a.units) == 0 {
			return
		}
		d := document{units: make([]*Unit, len(a.units)), unitTF: a.unitTF, tf: a.tf, n: a.n, item: item}
		for i := range a.units {
			u := a.units[i]
			fill(&u)
			d.units[i] = &u
		}
		out = append(out, d)
	}
	for _, rec := range recs {
		target := rec.Name() // pm show --record takes a sprint's, project's or design page's name when only one has it
		if t := rec.Type(); t == "doc" || t == "postmortem" || named[target] > 1 {
			target = rec.Rel
		}
		date, state := "-", "-"
		switch rec.Type() {
		case "sprint", "project":
			if it := x.Get(rec.Bead()); it != nil {
				date, state = itemDate(it), site.State(it, x)
			}
		case "design":
			if d := dates[rec.Rel]; d.Updated != "" {
				date = d.Updated
			}
		}
		project := ""
		if p := records.ProjectOf(rec, recs, x); p != nil {
			project = p.Name()
		}
		address := records.ShellQuote(target)
		add(recA(rec), false, func(u *Unit) {
			if u.Date == "" {
				u.Date = date
			}
			u.State, u.Address, u.Project = state, address+u.section, project
		})
	}
	for _, it := range x.All() {
		if it.Type != item.Task && it.Type != item.Need {
			continue
		}
		project := ""
		for _, a := range x.Ancestors(it.ID) {
			if p, ok := projects[a]; ok {
				project = p
			}
		}
		add(itemA(it), true, func(u *Unit) {
			u.Date, u.State, u.Address, u.Project = itemDate(it), site.State(it, x), it.ID, project
		})
	}
	return out
}

// analyzeItem is a task's or a need's one unit: its title, description and close reason.
func analyzeItem(it *item.Item) *analysis {
	texts := []string{it.Title, it.Description, it.CloseReason}
	return (&analysis{units: []Unit{{Kind: string(it.Type), Text: strings.Join(texts, "\n"), snips: texts,
		doc: it.ID}}}).counted()
}

// analyzeRecord is a record's units, none for a record of no unit kind (a day page). A unit's Date is "" where the
// record's item or the design pages' dates give it (place).
func analyzeRecord(rec *records.Record) *analysis {
	kind := rec.Type()
	date := ""
	switch kind {
	case "sprint", "project", "design":
	case "doc", "postmortem":
		from := rec.Meta["date"].Str // a doc's header date; a postmortem's file name starts with its date
		if kind == "postmortem" {
			from = rec.Name()
		}
		date = "-"
		if d := datedName.FindString(from); d != "" {
			date = d
		}
	default:
		return &analysis{}
	}
	a := &analysis{}
	lead := len(Tokens(rec.Title()))
	parts, headings := sections(rec.Body, kind)
	add := func(kind, date, heading, body string, indexed ...string) { // indexed: the title, then these, then body
		if body = clean(body); body == "" {
			return
		}
		section := ""
		if heading != "" && headings[heading] == 1 { // pm show --section refuses a heading the record has twice
			section = " " + records.ShellQuote(heading)
		}
		text := strings.Join(append(append([]string{rec.Title()}, indexed...), body), "\n")
		a.units = append(a.units, Unit{Kind: kind, Date: date, Text: text, snips: []string{body}, doc: rec.Rel,
			lead: lead, section: section})
	}
	for _, s := range parts {
		switch {
		case kind != "sprint" && kind != "project" || !skipped[s.heading]:
			add(kind, date, s.heading, s.body, s.heading)
		case s.heading == "Decisions":
			for _, d := range records.Decisions(s.body) {
				day := d.Attrs["date"]
				if day == "" {
					day = "-"
				}
				add("decision", day, "Decisions", d.Body)
			}
		}
	}
	return a.counted()
}

// itemDate is an item's close date when it is closed, else its creation date.
func itemDate(it *item.Item) string {
	t := it.CreatedAt
	if it.Status == item.Closed && !it.ClosedAt.IsZero() {
		t = it.ClosedAt
	}
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.DateOnly)
}

// section is one part of a record body a unit may come from: its heading ("" for the text before the first heading
// that splits it) and its body.
type section struct{ heading, body string }

// sections splits a record body as its kind's units: at each # or ## heading; a design page's Design section also at
// each ### heading, its text before the first ### keeping the heading Design. A body starts after its heading's own
// lines. The headings are the ones pm show --record parses (records.Headings), so a unit's address names a section it
// prints; with how many headings have each text.
func sections(body, kind string) ([]section, map[string]int) {
	lines := strings.Split(body, "\n")
	heads := records.Headings(body)
	count := map[string]int{}
	for _, h := range heads {
		count[h.Text]++
	}
	text := func(from, to int) string { return strings.Join(lines[min(from, to):to], "\n") }
	end := func(i, level int) int { // the line where heading i's section ends: the next heading of level or higher
		for _, h := range heads[i+1:] {
			if h.Level <= level {
				return h.Line
			}
		}
		return len(lines)
	}
	first := len(lines)
	for _, h := range heads {
		if h.Level <= 2 {
			first = h.Line
			break
		}
	}
	out := []section{{"", text(0, first)}}
	for i, h := range heads {
		if h.Level > 2 {
			continue
		}
		stop := end(i, 2)
		if kind != "design" || h.Text != "Design" {
			out = append(out, section{h.Text, text(h.Next, stop)})
			continue
		}
		lead := stop
		for _, s := range heads[i+1:] {
			if s.Line < stop && s.Level == 3 {
				lead = s.Line
				break
			}
		}
		out = append(out, section{h.Text, text(h.Next, lead)})
		for j, s := range heads[i+1:] {
			if s.Line < stop && s.Level == 3 {
				out = append(out, section{s.Text, text(s.Next, end(i+1+j, 3))})
			}
		}
	}
	return out, count
}

// placeholders is the bodies of a section with nothing in it yet.
var placeholders = map[string]bool{records.NotClosed: true, records.NoneYet: true}

// clean is a section's body without its prompt lines and placeholder lines; "" when nothing but headings is left.
func clean(body string) string {
	var keep []string
	content := false
	for _, l := range strings.Split(records.StripPrompts(body), "\n") {
		t := strings.TrimSpace(l)
		if placeholders[t] {
			continue
		}
		if t != "" && !strings.HasPrefix(t, "#") {
			content = true
		}
		keep = append(keep, l)
	}
	if !content {
		return ""
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
