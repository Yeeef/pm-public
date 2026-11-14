package cli

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/Yeeef/pm/internal/search"
	"github.com/Yeeef/pm/internal/service"
	"github.com/Yeeef/pm/internal/store"
)

// relatedHits is how many pm search hits the related block prints: enough that a related record ranked below the top
// line still shows, few enough that the block stays shorter than the output it follows.
const relatedHits = 5

// related is the block pm sprint open, pm decision need and pm action need print after their own output: pm search's
// top hits for the words of text, in pm search's line format, under a line that names them possibly related, then the
// pm search command for more (the work-context design page, Related hits). It asks the pm service, as pm search does,
// so the hits come from the index the service holds over the store's files on disk. The caller runs it before it
// creates its item, so the item is never its own hit; exclude (item ids and record paths, search.Query's Exclude) is
// the work the item is raised under. "" when nothing matches; one line naming the error when the search fails, since
// the write it follows still runs.
func related(e *env, text string, exclude ...string) string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	if words == nil {
		return ""
	}
	q := search.Query{Terms: words, N: relatedHits, Exclude: exclude, Lines: true}
	out, err := service.Search(context.Background(), store.MainOf(e.records), q)
	if err != nil {
		return "\npossibly related prior work not searched: " + err.Error()
	}
	if out == "" {
		return ""
	}
	return "\npossibly related prior work (pm search on its words; read one with pm show):\n" + out +
		"\nmore: pm search " + strings.Join(words, " ")
}
