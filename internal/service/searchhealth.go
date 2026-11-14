package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	gosync "sync"
	"time"
)

// The search index's health: its heap and its searches' durations, which pm service status prints beside the stage 4
// trigger and pm show warns of while one is crossed. The service keeps them in .pm/run/search.json, written after each
// search; Run removes the file at start, so a service with no search since its start has no index and no file.
//
// The measures, all inside the service (the CLI's own start is not in them):
//   - a search's duration: from the request read to the answer or the scan's error ready, the wait for the index's
//     lock included; the p50 is over the last SearchWindow searches since the start;
//   - the first search after the start: the one that built the index;
//   - the heap: the service's live heap (runtime.MemStats.HeapAlloc right after a runtime.GC) after a search, less the
//     live heap the first search measured before it built the index. So it is the index's heap plus whatever else the
//     service grew since: an upper bound. It is measured after the first search, then after a search at most once per
//     HeapEvery, on a goroutine of its own, so no search waits on the collection; only the first search waits on the
//     one before the build, which its duration does not count.

// The stage 4 trigger of the Search index design page (its Stages table; SearchIndexPage): stage 4 is due once one of
// these is crossed. Change them only with that page.
const (
	SearchP50Limit   = 50 * time.Millisecond // a search's p50 in the service
	SearchHeapLimit  = 300 * 1000 * 1000     // bytes of the index's heap
	FirstSearchLimit = time.Second           // the first search after a start, which builds the index
)

// SearchIndexPage is the Search index design page, on pm's public records branch.
const SearchIndexPage = "https://github.com/Yeeef/pm/blob/records/design/search-index.md"

// SearchWindow is how many of the last searches the p50 is over.
const SearchWindow = 100

// HeapEvery is the least time between two heap measures after the first.
var HeapEvery = time.Minute

// Limits is a stage 4 trigger: StageFour, or lower ones in tests.
type Limits struct {
	P50, First time.Duration
	Heap       uint64
}

// StageFour is the Search index design page's stage 4 trigger.
var StageFour = Limits{P50: SearchP50Limit, First: FirstSearchLimit, Heap: SearchHeapLimit}

// SearchHealth is .pm/run/search.json: the measures since the service's last start.
type SearchHealth struct {
	Started  string    `json:"started"`   // the service's start, RFC 3339
	Searches int       `json:"searches"`  // answered since the start, the scan's errors included
	FirstMS  float64   `json:"first_ms"`  // the first search's duration
	RecentMS []float64 `json:"recent_ms"` // the last SearchWindow searches' durations, oldest first
	BaseHeap uint64    `json:"base_heap"` // the live heap before the index was built
	Heap     uint64    `json:"heap"`      // the live heap at HeapAt; 0 until measured
	HeapAt   string    `json:"heap_at"`
}

// searchHealth is the service's copy of the measures; mu orders its changes and the file's writes.
type searchHealth struct {
	mu        gosync.Mutex
	h         SearchHealth
	based     bool      // BaseHeap is measured
	measuring bool      // a heap measure is under way
	measured  time.Time // the last heap measure's start
}

func searchFile(main string) string { return filepath.Join(RunDir(main), "search.json") }

// ReadSearchHealth is the measures the service last wrote; nil when it has answered no search since its start.
func ReadSearchHealth(main string) (*SearchHealth, error) {
	data, err := os.ReadFile(searchFile(main))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var h SearchHealth
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, fmt.Errorf("%s is not JSON: %v", searchFile(main), err)
	}
	return &h, nil
}

// liveHeap is the live heap: HeapAlloc right after a collection.
func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// startHealth clears the last run's measures: a started service has built no index.
func (s *server) startHealth(at time.Time) error {
	s.health.h = SearchHealth{Started: at.UTC().Format(time.RFC3339)}
	if err := os.Remove(searchFile(s.d.Main)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// beforeSearch measures the live heap before the first search builds the index.
func (s *server) beforeSearch() {
	x := &s.health
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.based {
		x.h.BaseHeap, x.based = liveHeap(), true
	}
}

// searched records a search answered in took, writes the measures, and starts a heap measure when one is due.
func (s *server) searched(took time.Duration) {
	x := &s.health
	x.mu.Lock()
	defer x.mu.Unlock()
	ms := float64(took.Microseconds()) / 1000
	if x.h.Searches == 0 {
		x.h.FirstMS = ms
	}
	x.h.Searches++
	x.h.RecentMS = append(x.h.RecentMS, ms)
	if n := len(x.h.RecentMS); n > SearchWindow {
		x.h.RecentMS = slices.Clone(x.h.RecentMS[n-SearchWindow:])
	}
	s.writeHealth()
	if !x.measuring && (x.measured.IsZero() || time.Since(x.measured) >= HeapEvery) {
		x.measuring, x.measured = true, time.Now()
		s.spawn(s.measureHeap) // a wait-socket request: Run shuts that socket down before it waits on spawn's group
	}
}

// measureHeap measures the live heap and writes it.
func (s *server) measureHeap() {
	start := time.Now()
	heap := liveHeap()
	took := time.Since(start)
	x := &s.health
	x.mu.Lock()
	defer x.mu.Unlock()
	x.h.Heap, x.h.HeapAt, x.measuring = heap, start.UTC().Format(time.RFC3339), false
	s.writeHealth()
	s.logf("search heap live=%s index=%s gc=%dms", mb(int64(heap)), mb(int64(x.h.indexHeap())), took.Milliseconds())
}

// writeHealth writes the measures; under health.mu. A failure is logged: the searches go on.
func (s *server) writeHealth() {
	data, err := json.MarshalIndent(s.health.h, "", " ")
	if err == nil {
		err = os.MkdirAll(RunDir(s.d.Main), 0o755)
	}
	tmp := searchFile(s.d.Main) + ".tmp"
	if err == nil {
		err = os.WriteFile(tmp, append(data, '\n'), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, searchFile(s.d.Main))
	}
	if err != nil {
		s.logf("error: writing the search measures: %v", err)
	}
}

// indexHeap is the heap the index holds at most: the live heap less the one before the build; 0 until measured.
func (h *SearchHealth) indexHeap() uint64 {
	if h.Heap < h.BaseHeap {
		return 0
	}
	return h.Heap - h.BaseHeap
}

// p50 is the median of the recent searches' durations (the lower middle one of an even count).
func (h *SearchHealth) p50() time.Duration {
	if len(h.RecentMS) == 0 {
		return 0
	}
	d := slices.Clone(h.RecentMS)
	slices.Sort(d)
	return time.Duration(d[(len(d)-1)/2] * float64(time.Millisecond))
}

// msText is d in ms to a tenth below a second, else in s to a hundredth.
func msText(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000)
	}
	return fmt.Sprintf("%.2f s", d.Seconds())
}

// Crossed is each limit of l that h crosses, as "what, over the limit".
func (h *SearchHealth) Crossed(l Limits) []string {
	var out []string
	if p := h.p50(); p > l.P50 {
		out = append(out, fmt.Sprintf("a search's p50 in the pm service is %s, over %s", msText(p), msText(l.P50)))
	}
	if ix := h.indexHeap(); h.Heap > 0 && ix > l.Heap {
		out = append(out, fmt.Sprintf("the index's heap is %s, over %s", mb(int64(ix)), mb(int64(l.Heap))))
	}
	if f := time.Duration(h.FirstMS * float64(time.Millisecond)); f > l.First {
		out = append(out, fmt.Sprintf("the first search after the start took %s, over %s", msText(f), msText(l.First)))
	}
	return out
}

// SearchLines is pm service status's lines on the search index, against l.
func SearchLines(main string, l Limits) []string {
	h, err := ReadSearchHealth(main)
	switch {
	case err != nil:
		return []string{"search    " + err.Error()}
	case h == nil:
		return []string{fmt.Sprintf("search    no index built yet: no search since the pm service started (stage 4 is "+
			"due past a p50 of %s, a heap of %s or a first search of %s: %s)", msText(l.P50), mb(int64(l.Heap)),
			msText(l.First), SearchIndexPage)}
	}
	mark := func(over bool) string {
		if over {
			return "  OVER the limit"
		}
		return ""
	}
	p, f := h.p50(), time.Duration(h.FirstMS*float64(time.Millisecond))
	heap := "not measured yet"
	if h.Heap > 0 {
		heap = fmt.Sprintf("%s at %s: the service's live heap %s less %s before the build, an upper bound",
			mb(int64(h.indexHeap())), h.HeapAt, mb(int64(h.Heap)), mb(int64(h.BaseHeap)))
	}
	return []string{
		fmt.Sprintf("search    index built by the first search since the pm service started at %s; %d searches "+
			"since; stage 4 is due past any limit (%s)", h.Started, h.Searches, SearchIndexPage),
		fmt.Sprintf("search    p50 %s in the service over the last %d searches (limit %s)%s", msText(p),
			len(h.RecentMS), msText(l.P50), mark(p > l.P50)),
		fmt.Sprintf("search    first search since the start %s, the index's build included (limit %s)%s", msText(f), msText(l.First), mark(f > l.First)),
		fmt.Sprintf("search    heap %s (limit %s)%s", heap, mb(int64(l.Heap)), mark(h.Heap > 0 && h.indexHeap() > l.Heap)),
	}
}

// SearchWarning is pm show's line while the search index crosses a limit of l, naming it and the Search index page;
// "" while none is crossed or no index is built.
func SearchWarning(main string, l Limits) string {
	h, err := ReadSearchHealth(main)
	if err != nil {
		return "warning: the search index's measures do not read (pm service status): " + err.Error()
	}
	if h == nil {
		return ""
	}
	crossed := h.Crossed(l)
	if len(crossed) == 0 {
		return ""
	}
	return "warning: the search index crossed its stage 4 trigger: " + strings.Join(crossed, "; ") +
		"; stage 4 is due (pm service status; the Search index design page, " + SearchIndexPage + ")"
}
