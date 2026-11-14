package service

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yeeef/pm/internal/records"
	"github.com/Yeeef/pm/internal/search"
	pmstore "github.com/Yeeef/pm/internal/store"
	"github.com/Yeeef/pm/internal/work"
)

// gitIn runs git in dir with env added, failing t on an error.
func gitIn(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// commitRecords commits the records store dir's files on its branch on day (YYYY-MM-DD).
func commitRecords(t *testing.T, dir, day string) {
	t.Helper()
	gitIn(t, dir, nil, "add", "-A")
	gitIn(t, dir, []string{"GIT_COMMITTER_DATE=" + day + "T12:00:00Z"}, "commit", "-q", "--allow-empty", "-m", "records")
}

// writeRecords writes texts (by rel) into the records store dir, and commits them on its branch on day (YYYY-MM-DD)
// unless day is "".
func writeRecords(t *testing.T, dir, day string, texts map[string]string) {
	t.Helper()
	for rel, text := range texts {
		p := filepath.Join(dir, rel+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if day != "" {
		commitRecords(t, dir, day)
	}
}

// demoRecords is a records store at dir, on its branch: a project, its sprint and a design page, committed on
// 2026-01-01.
func demoRecords(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, nil, "init", "-q", "-b", pmstore.Branch)
	writeRecords(t, dir, "2026-01-01", map[string]string{
		"projects/demo":  "---\ntype: project\ntitle: Demo\nbead: p\n---\n\n## Goal\n\nA lexer.\n",
		"sprints/demo-1": "---\ntype: sprint\ntitle: Lexer\nbead: p.1\n---\n\n## Goal\n\nThe lexer runs.\n",
		"design/lexer":   "---\ntype: design\ntitle: The lexer\nproject: demo\n---\n\n## Problem\n\nLexing tokens.\n",
	})
}

func demoWork() *fakeWork {
	return newFakeWork(
		work.Item{ID: "p", Type: work.Project, Title: "Demo", Status: work.Open},
		work.Item{ID: "p.1", Type: work.Sprint, Parent: "p", Title: "Lexer", Status: work.Open},
		work.Item{ID: "p.1.1", Type: work.Task, Parent: "p.1", Title: "Write the lexer", Status: work.Open},
	)
}

// itemsOf is w's items as the store gives them, read without a connection.
func itemsOf(w *fakeWork) []work.Item {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []work.Item
	for _, it := range w.items {
		out = append(out, deep(it))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// scanned is pm search's output for q as the scan gives it: the records under dir read, their design dates and w's
// items, every unit built anew.
func scanned(t *testing.T, dir string, w *fakeWork, q search.Query) string {
	t.Helper()
	recs, err := records.Read(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dates, err := pmstore.DesignDates(dir, recs)
	if err != nil {
		t.Fatal(err)
	}
	out, err := search.Run(q, recs, itemsOf(w), dates)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var lexerQuery = search.Query{Terms: []string{"lexer", "tokens"}, N: 10}

// TestASearchAnswersWhatTheScanAnswersAsTheStoresMove: the service's answer equals the scan's over the stores as they
// are at the search: built at the first search, then caught up after each change to the record files, the records
// branch and the work store; with nothing moved, it reads no item again.
func TestASearchAnswersWhatTheScanAnswersAsTheStoresMove(t *testing.T) {
	w := demoWork()
	s := serve(t, w, "")
	dir := store(s.main)
	demoRecords(t, dir)
	check := func(step, holds string) {
		t.Helper()
		got, err := Search(context.Background(), s.main, lexerQuery)
		if err != nil {
			t.Fatalf("%s: %v; log:\n%s", step, err, s.log.String())
		}
		if want := scanned(t, dir, w, lexerQuery); got != want || !strings.Contains(got, holds) {
			t.Errorf("%s: the service answered\n%s\nthe scan, which holds %q:\n%s", step, got, holds, want)
		}
	}
	check("built", "2026-01-01")
	w.mu.Lock()
	reads := w.reads
	w.mu.Unlock()
	check("nothing moved", "lexer Problem")
	w.mu.Lock()
	if w.reads != reads {
		t.Errorf("a search with nothing moved read the items again: %d reads, want %d", w.reads, reads)
	}
	w.mu.Unlock()
	writeRecords(t, dir, "", map[string]string{
		"sprints/demo-1": "---\ntype: sprint\ntitle: Lexer\nbead: p.1\n---\n\n## Goal\n\nThe lexer runs on tokens.\n"})
	check("a record edited, not committed", "demo-1 Goal")
	writeRecords(t, dir, "2026-02-01", map[string]string{
		"design/lexer": "---\ntype: design\ntitle: The lexer\nproject: demo\n---\n\n## Problem\n\nLexing tokens fast.\n"})
	check("a record committed", "2026-02-01")
	writeRecords(t, dir, "", map[string]string{
		"design/lexer": "---\ntype: design\ntitle: The lexer\nproject: demo\n---\n\n## Problem\n\nLexing tokens, faster.\n"})
	check("a design page edited, not committed", "2026-02-01")
	commitRecords(t, dir, "2026-03-01")
	check("the records branch moved with no file changed", "2026-03-01")
	writeRecords(t, dir, "", map[string]string{
		"docs/2026-01-05-notes": "---\ntype: doc\ntitle: Lexer notes\ndate: 2026-01-05\nproject: demo\n---\n\nTokens.\n"})
	check("a record added", "docs/2026-01-05-notes")
	if err := os.Rename(filepath.Join(dir, "docs/2026-01-05-notes.md"), filepath.Join(dir, "docs/2026-01-05-lexer-notes.md")); err != nil {
		t.Fatal(err)
	}
	check("a record renamed", "docs/2026-01-05-lexer-notes")
	if err := os.Remove(filepath.Join(dir, "design/lexer.md")); err != nil {
		t.Fatal(err)
	}
	check("a record deleted", "demo-1 Goal")
	w.set(work.Item{ID: "p.1.1", Type: work.Task, Parent: "p.1", Title: "Write the lexer's tokens", Status: work.Closed})
	check("an item written", "p.1.1")
}

// A search whose snapshot is at the work store's mark takes the items from it, reading none; once the mark moves past
// the snapshot, it reads them from the store.
func TestASearchTakesTheItemsFromTheSnapshotAtTheMark(t *testing.T) {
	dir := shortTemp(t)
	demoRecords(t, dir)
	w := demoWork()
	s, err := newServer(Deps{Records: dir, Open: w.Open, Mark: w.Mark, Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	defer s.stop()
	mark, _ := w.Mark() //nolint:errcheck // the fake's mark does not fail
	snap := &snapshot{fp: mark}
	for _, it := range itemsOf(w) {
		snap.order = append(snap.order, &it)
	}
	s.setSnap(snap)
	got, err := s.find(lexerQuery)
	if want := scanned(t, dir, w, lexerQuery); err != nil || got != want {
		t.Fatalf("at the snapshot's mark: %v\n%s\nwant\n%s", err, got, want)
	}
	if w.opens != 0 {
		t.Errorf("a search at the snapshot's mark opened the store %d times", w.opens)
	}
	w.set(work.Item{ID: "p.1.2", Type: work.Task, Parent: "p.1", Title: "Test the lexer", Status: work.Open})
	got, err = s.find(lexerQuery)
	if want := scanned(t, dir, w, lexerQuery); err != nil || got != want || !strings.Contains(got, "p.1.2") {
		t.Fatalf("past the snapshot's mark: %v\n%s\nwant\n%s", err, got, want)
	}
	if w.opens != 1 {
		t.Errorf("a search past the snapshot's mark opened the store %d times, want 1", w.opens)
	}
}

// Searches at once each get the scan's answer (run under -race by make test-go).
func TestSearchesAtOnceEachGetTheScansAnswer(t *testing.T) {
	w := demoWork()
	s := serve(t, w, "")
	dir := store(s.main)
	demoRecords(t, dir)
	want := scanned(t, dir, w, lexerQuery)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			got, err := Search(context.Background(), s.main, lexerQuery)
			if err == nil && got != want {
				err = errors.New("answered\n" + got)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// A search from another pm version is refused (409), which pm search turns into the work store's version refusal.
func TestASearchFromAnotherVersionIsRefused(t *testing.T) {
	s := serve(t, demoWork(), "")
	_, err := post(context.Background(), s.main, SearchRequest{Version: "0.0.1", Query: lexerQuery})
	if !errors.Is(err, ErrSearchUnreached) || !strings.Contains(err.Error(), "409 the pm service runs pm "+Version()+
		", but this search runs pm 0.0.1") {
		t.Errorf("got %v", err)
	}
}

// A search under way when the service stops ends before Run returns, so it never reaches the store after; a search
// that finds the service stopping touches no store.
func TestASearchUnderWayWhenTheServiceStopsEndsBeforeRunReturns(t *testing.T) {
	w := demoWork()
	s := serve(t, w, "", func(*Deps) { ServeCheck = time.Hour }) // quick's cleanup restores it
	demoRecords(t, store(s.main))
	w.set(work.Item{ID: "p.1.2", Type: work.Task, Parent: "p.1", Title: "Test the lexer", Status: work.Open})
	h := w.holdNextOpen() // the snapshot is behind the mark, so the search opens the store
	done := make(chan error, 1)
	go func() {
		_, err := Search(context.Background(), s.main, lexerQuery)
		done <- err
	}()
	<-h.entered
	s.stopped = true
	s.setPin("9.9.9")
	s.get("/") // wakes the refresher, which finds the pin moved and stops the service
	select {
	case err := <-s.done:
		t.Fatalf("Run returned with a search under way: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(h.release)
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return 5 s after the search went on")
	}
	if err := <-done; !errors.Is(err, ErrSearchUnreached) {
		t.Errorf("the search under way: got %v, want the service stopping", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.late != 0 {
		t.Errorf("%d calls reached the store after Run returned", w.late)
	}
}

// A search with no service to answer it is ErrSearchUnreached and names pm service restart, which pm search gives
// when the work store's connection does not refuse first.
func TestASearchWithNoServiceIsUnreached(t *testing.T) {
	_, err := Search(context.Background(), shortTemp(t), search.Query{Terms: []string{"x"}, N: 1})
	if !errors.Is(err, ErrSearchUnreached) || !strings.Contains(err.Error(), "run pm service restart") {
		t.Errorf("got %v", err)
	}
}
