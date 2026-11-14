package service

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Yeeef/pm/internal/search"
)

// The service's searches reach pm service status's lines and pm show's warning: none before a search, the three
// measures after; at the real limits pm show warns of nothing on a small corpus, and at limits lowered below what the
// searches measured it names each crossed limit and the Search index page.
func TestTheSearchMeasuresReachStatusAndShowAgainstTheLimits(t *testing.T) {
	s := serve(t, demoWork(), "")
	demoRecords(t, store(s.main))
	lines := strings.Join(SearchLines(s.main, StageFour), "\n")
	if !strings.Contains(lines, "no index built yet") || SearchWarning(s.main, Limits{}) != "" {
		t.Fatalf("before any search: status %q, show %q", lines, SearchWarning(s.main, Limits{}))
	}
	for range 3 {
		if _, err := Search(context.Background(), s.main, lexerQuery); err != nil {
			t.Fatalf("%v; log:\n%s", err, s.log.String())
		}
	}
	var h *SearchHealth
	var err error
	eventually(t, "the heap measured", func() bool {
		h, err = ReadSearchHealth(s.main)
		return err != nil || h != nil && h.Heap > 0
	})
	if err != nil || h == nil || h.Searches != 3 || len(h.RecentMS) != 3 || h.FirstMS <= 0 || h.Heap == 0 ||
		h.BaseHeap == 0 {
		t.Fatalf("the measures after 3 searches: %+v, %v", h, err)
	}
	lines = strings.Join(SearchLines(s.main, StageFour), "\n")
	for _, want := range []string{"3 searches since", "over the last 3 searches (limit 50.0 ms)",
		"included (limit 1.00 s)", "before the build, an upper bound (limit 300.0 MB)", SearchIndexPage} {
		if !strings.Contains(lines, want) {
			t.Errorf("status lacks %q:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "OVER") {
		t.Errorf("status marks a limit crossed at the real limits:\n%s", lines)
	}
	if got := SearchWarning(s.main, StageFour); got != "" {
		t.Errorf("pm show at the real limits: %q, want no line", got)
	}
	got := SearchWarning(s.main, Limits{Heap: h.indexHeap()}) // durations' limits at 0: every search is over them
	for _, want := range []string{"crossed its stage 4 trigger", "a search's p50 in the pm service is",
		"over 0.0 ms", "the first search after the start took", SearchIndexPage} {
		if !strings.Contains(got, want) {
			t.Errorf("pm show at lowered limits lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "heap") || strings.Count(got, "\n") != 0 {
		t.Errorf("pm show names a limit not crossed, or takes more than one line: %q", got)
	}
	// the heap's limit lowered, on measures whose index heap is 2 bytes: the live heap moves with the whole process
	hh := *h
	hh.Heap = hh.BaseHeap + 2
	if got := hh.Crossed(Limits{P50: time.Hour, First: time.Hour, Heap: 1}); len(got) != 1 ||
		!strings.HasPrefix(got[0], "the index's heap is") {
		t.Errorf("the heap's limit lowered: %q", got)
	}
}

// The p50 is over the last SearchWindow searches, and a start clears the last run's measures.
func TestTheP50IsOverTheLastSearchesAndAStartClearsThem(t *testing.T) {
	main := shortTemp(t)
	s, err := newServer(Deps{Main: main, Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.startHealth(time.Now()); err != nil {
		t.Fatal(err)
	}
	for i := range SearchWindow + 50 {
		took := time.Millisecond
		if i < 50 {
			took = time.Hour // only the first 50, which leave the window
		}
		s.searched(took)
	}
	s.wg.Wait()
	h, err := ReadSearchHealth(main)
	if err != nil || h == nil || len(h.RecentMS) != SearchWindow || h.p50() != time.Millisecond ||
		h.Searches != SearchWindow+50 || h.FirstMS != float64(time.Hour.Milliseconds()) {
		t.Fatalf("got %+v, %v", h, err)
	}
	if err := s.startHealth(time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(searchFile(main)); !os.IsNotExist(err) {
		t.Errorf("a start left the last run's measures: %v", err)
	}
}

// A first search that builds the index and then fails on its query is the first search: its duration holds the build.
func TestAFirstSearchThatFailsAfterTheBuildIsTheFirstSearch(t *testing.T) {
	s := serve(t, demoWork(), "")
	demoRecords(t, store(s.main))
	q := search.Query{Terms: []string{"lexer"}, Project: "nope", N: 1}
	if _, err := Search(context.Background(), s.main, q); err == nil || errors.Is(err, ErrSearchUnreached) {
		t.Fatalf("a search of an unknown project: %v", err)
	}
	if _, err := Search(context.Background(), s.main, lexerQuery); err != nil {
		t.Fatal(err)
	}
	h, err := ReadSearchHealth(s.main)
	if err != nil || h == nil || h.Searches != 2 || h.FirstMS != h.RecentMS[0] {
		t.Fatalf("got %+v, %v", h, err)
	}
}
