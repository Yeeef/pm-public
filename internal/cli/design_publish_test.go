package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yeeef/pm/internal/design"
	"github.com/Yeeef/pm/internal/records"
	"github.com/Yeeef/pm/internal/store"
	"github.com/Yeeef/pm/internal/work"
	"github.com/Yeeef/pm/internal/work/worktest"
)

// The expected outcomes follow from the record-drafts page (Publish at sprint close, its early publish) and the
// command's owner-set rules, not from this code: pm design publish publishes one page's drafts for an open sprint from
// every worktree, as the close would, with a sprint decision of why, in one records commit; the sprint's other pages
// stay drafts, and the close publishes the page again only from a later edit.

// lexerToo adds a second design page, lexer, that sprint demo.1 links, and brings both workspaces up to it.
func lexerToo(t *testing.T, records string, ws ...store.Workspace) {
	t.Helper()
	writeFile(t, filepath.Join(records, "design/lexer.md"), strings.Replace(design0("Lexer"), "## Problem\n",
		"## Problem\n\nL1\n", 1))
	edit(t, filepath.Join(records, "sprints/demo-1.md"), "[Parser](../design/parser.md)",
		"[Parser](../design/parser.md), [Lexer](../design/lexer.md)")
	run(t, records, "git add -A", "git commit -qm 'the lexer page'")
	for _, w := range ws {
		mustPM(t, w.Code, "finding", "add", "--sprint", "demo.2", w.Name+" follows.")
	}
}

func design0(title string) string { return records.DesignText(title, "demo") }

// The page's drafts in two worktrees publish in one records commit with the decision; the other page stays a draft,
// and the close then publishes only that one.
func TestDesignPublishPublishesOnePageBeforeTheClose(t *testing.T) {
	_, records, one, two := workspaces(t)
	lexerToo(t, records, one, two)
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	edit(t, filepath.Join(two.Dir, "design/parser.md"), "\nP2\n", "\nP2 by two\n")
	edit(t, filepath.Join(two.Dir, "design/lexer.md"), "\nL1\n", "\nL1 by two\n")
	mustPM(t, two.Code, "commit", "-m", "two's pages", "records/design/parser.md", "records/design/lexer.md")
	lexer := gitOut(t, records, "show", "records:design/lexer.md")

	before := gitOut(t, records, "rev-parse", "records")
	out := mustPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"The owner reviews the parser now.")
	if !strings.Contains(out, "published design/parser.md") {
		t.Errorf("pm design publish said %q", out)
	}
	if n := gitOut(t, records, "rev-list", "--count", before+"..records"); n != "1" {
		t.Fatalf("the publish made %s records commits; want one", n)
	}
	page := gitOut(t, records, "show", "records:design/parser.md")
	if !strings.Contains(page, "\nP1 by one\n") || !strings.Contains(page, "\nP2 by two\n") {
		t.Errorf("the published page lacks a draft:\n%s", page)
	}
	if got := gitOut(t, records, "show", "records:design/lexer.md"); got != lexer {
		t.Errorf("the publish changed the lexer page:\n%s", got)
	}
	if msg := gitOut(t, records, "log", "-1", "--format=%B", "records"); !strings.Contains(msg,
		"Published: design/parser.md demo.1") {
		t.Errorf("the publish's commit: %q", msg)
	}
	sprint := gitOut(t, records, "show", "records:sprints/demo-1.md")
	if !strings.Contains(sprint, "::: decision {source=agent date="+store.Today()+"}\nPublished the design page parser "+
		"before the sprint's close.\nThe owner reviews the parser now.\n:::") {
		t.Errorf("the sprint record lacks the decision:\n%s", sprint)
	}
	if got := draftPages(t, records, one); len(got) != 0 {
		t.Errorf("one still drafts %v", got)
	}
	if got := draftPages(t, records, two); len(got) != 1 || got["design/lexer.md"] != "demo.1" {
		t.Errorf("two drafts %v; want only the lexer page, for demo.1", got)
	}

	closeReady(t, records)
	before = gitOut(t, records, "rev-parse", "records")
	if out := mustPM(t, one.Code, "sprint", "close", "demo.1"); !strings.Contains(out, "published design/lexer.md") ||
		strings.Contains(out, "parser") {
		t.Errorf("the close said %q; want only the lexer published", out)
	}
	if got := gitOut(t, records, "diff", "--name-only", before, "records", "--", "design"); got != "design/lexer.md" {
		t.Errorf("the close changed %q; want only the lexer page", got)
	}
	if got := gitOut(t, records, "show", "records:design/parser.md"); got != page {
		t.Errorf("the close changed the published parser page:\n%s", got)
	}
}

// A later edit of the page in the same sprint drafts it again, and the sprint's close publishes it.
func TestALaterEditOfAnEarlyPublishedPageDraftsAndPublishesAtTheClose(t *testing.T) {
	_, records, one, _ := workspaces(t)
	path := filepath.Join(one.Dir, "design/parser.md")
	edit(t, path, "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	mustPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason", "R.")
	edit(t, path, "\nP2\n", "\nP2, later\n")
	mustPM(t, one.Code, "commit", "-m", "later", "records/design/parser.md")
	if got := draftPages(t, records, one); len(got) != 1 || got["design/parser.md"] != "demo.1" {
		t.Fatalf("one's draft after the later edit: %v; want the parser page for demo.1", got)
	}
	closeReady(t, records)
	if out := mustPM(t, one.Code, "sprint", "close", "demo.1"); !strings.Contains(out, "published design/parser.md") {
		t.Errorf("the close said %q", out)
	}
	page := gitOut(t, records, "show", "records:design/parser.md")
	if !strings.Contains(page, "\nP1 by one\n") || !strings.Contains(page, "\nP2, later\n") {
		t.Errorf("the published page after the close:\n%s", page)
	}
}

// With no draft of the page for the sprint, or without a reason, the publish is refused and changes nothing.
func TestDesignPublishIsRefusedWithNoDraftOrReason(t *testing.T) {
	_, records, one, _ := workspaces(t)
	before := gitOut(t, records, "rev-parse", "records")
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "sprint demo.1 has no draft of the design page parser to publish") {
		t.Errorf("a publish with no draft: exit %d %q", code, errs)
	}
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.2", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "sprint demo.2 has no draft of the design page parser to publish") {
		t.Errorf("a publish for a sprint the draft is not tagged with: exit %d %q", code, errs)
	}
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		" "); code != 1 || !strings.Contains(errs, "--reason is empty") {
		t.Errorf("a publish with an empty reason: exit %d %q", code, errs)
	}
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP2\n", "\nP2, not committed\n")
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "records/design/parser.md has uncommitted edits in this worktree's "+
		"records workspace") {
		t.Errorf("a publish with an uncommitted edit: exit %d %q", code, errs)
	}
	if got := gitOut(t, records, "rev-parse", "records"); got != before {
		t.Errorf("a refused publish committed %s", gitOut(t, records, "log", "-1", "--format=%s", got))
	}
	if got := draftPages(t, records, one); got["design/parser.md"] != "demo.1" {
		t.Errorf("a refused publish dropped the draft: %v", got)
	}
}

// The publish holds the page's covers to the remote's main as the close does: refused while a pattern names a file
// main lacks; once main has it, it publishes, and the design-page gate, which refused the sprint before, counts the
// page as updated in the sprint.
func TestDesignPublishHoldsTheCoversToMain(t *testing.T) {
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z") // every commit before the publish predates the sprint
	opened := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	root, dir, one, _ := workspaces(t)
	origin := filepath.Join(filepath.Dir(root), "origin.git")
	writeFile(t, filepath.Join(root, "src/parser.go"), "package src\n")
	run(t, root, "git add src", "git commit -qm parser", "git init -q --bare "+origin, "git remote add origin "+origin,
		"git config pm.clone 0123456789ab", "git push -q origin main", "git fetch -q origin")
	edit(t, filepath.Join(dir, "design/parser.md"), "project: demo\n", "project: demo\ncovers: [src/parser.go]\n")
	run(t, dir, "git commit -qam 'the parser page names its file'")
	mustPM(t, one.Code, "finding", "add", "--sprint", "demo.1", "One follows.")
	run(t, one.Code, "git merge -q main")
	writeFile(t, filepath.Join(one.Code, "src/tables.go"), "package src\n")
	run(t, one.Code, "git add src", "git commit -qm tables")
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "covers: [src/parser.go]",
		"covers: [src/parser.go, src/tables.go]")
	mustPM(t, one.Code, "commit", "-m", "tables", "records/design/parser.md")
	before := gitOut(t, dir, "rev-parse", "records")
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "the design pages it publishes have covers patterns that name files "+
		`origin/main does not have: design/parser.md: covers pattern "src/tables.go"`) ||
		!strings.Contains(errs, "then pm design publish parser --sprint demo.1 again") {
		t.Fatalf("a publish before main has the file: exit %d %q", code, errs)
	}
	if got := gitOut(t, dir, "rev-parse", "records"); got != before {
		t.Fatal("the refused publish changed records")
	}

	if _, err := gate(t, dir, opened); err == nil {
		t.Fatal("the gate passed before the publish, with no draft given it")
	}

	run(t, root, "git merge -q one", "git push -q origin main")
	t.Setenv("GIT_COMMITTER_DATE", "2026-03-01T00:00:00Z")
	mustPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason", "R.")
	if got := gitOut(t, dir, "show", "records:design/parser.md"); !strings.Contains(got, "src/tables.go") {
		t.Fatalf("the page was not published:\n%s", got)
	}
	if verdicts, err := gate(t, dir, opened); err != nil || len(verdicts) != 1 || !verdicts[0].Edited {
		t.Errorf("the gate after the publish: %v, %+v; want the parser page counted as updated", err, verdicts)
	}
}

// gate is the design-page gate for sprint demo.1, opened at opened, on a PR that changes src/parser.go, with no draft
// given it: only a records commit of the page since the sprint opened counts the page as updated.
func gate(t *testing.T, dir string, opened time.Time) ([]design.Verdict, error) {
	t.Helper()
	recs, err := records.Read(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rec *records.Record
	for _, r := range recs {
		if r.Bead() == "demo.1" {
			rec = r
		}
	}
	return design.Gate(dir, "", []design.Sprint{{Record: rec, Opened: opened}}, recs,
		func() ([]string, error) { return []string{"src/parser.go"}, nil })
}

// A refusal of the publish names the publish as the way back, where the close's names the close: an overlap with what
// the records branch published since the draft's base.
func TestDesignPublishRefusalsNameThePublishToRunAgain(t *testing.T) {
	_, records, one, _ := workspaces(t)
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	edit(t, filepath.Join(records, "design/parser.md"), "\nP1\n", "\nP1 by sprint two\n")
	run(t, records, "git commit -qam 'sprint two published the parser'")
	_, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason", "R.")
	if code != 1 || !strings.Contains(errs, "records/design/parser.md on drafts/one overlaps what the records branch "+
		"published since its base") || !strings.HasSuffix(strings.TrimSpace(errs),
		"resolve them, pm commit --sprint demo.1 it, then pm design publish parser --sprint demo.1 again") {
		t.Errorf("the publish over an overlap: exit %d %q", code, errs)
	}
	closeReady(t, records)
	_, errs, code = runPM(t, one.Code, "sprint", "close", "demo.1")
	if code != 1 || !strings.HasSuffix(strings.TrimSpace(errs),
		"resolve them, pm commit --sprint demo.1 it, then pm sprint close demo.1 again") {
		t.Errorf("the close over the same overlap: exit %d %q", code, errs)
	}
}

// After an early publish and a later edit of the page, the close's --discard drops the new draft and keeps the
// early-published page; a close that published the page itself still cannot discard it.
func TestTheCloseDiscardsALaterDraftOfAnEarlyPublishedPage(t *testing.T) {
	_, records, one, _ := workspaces(t)
	path := filepath.Join(one.Dir, "design/parser.md")
	edit(t, path, "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	mustPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason", "R.")
	early := gitOut(t, records, "show", "records:design/parser.md")
	edit(t, path, "\nP2\n", "\nP2, later\n")
	mustPM(t, one.Code, "commit", "-m", "later", "records/design/parser.md")
	closeReady(t, records)
	out := mustPM(t, one.Code, "sprint", "close", "demo.1", "--discard", "parser", "--reason", "The early text holds.")
	if !strings.Contains(out, "discarded the drafts of parser") || strings.Contains(out, "; published") {
		t.Errorf("the close said %q", out)
	}
	if got := gitOut(t, records, "show", "records:design/parser.md"); got != early {
		t.Errorf("the close changed the early-published page:\n%s", got)
	}
	if got := draftPages(t, records, one); len(got) != 0 {
		t.Errorf("one still drafts %v", got)
	}
	if !strings.Contains(gitOut(t, records, "show", "records:sprints/demo-1.md"), "The early text holds.\n"+
		"Its drafts are discarded at the sprint's close, not published.") {
		t.Error("the sprint record lacks the discard")
	}
}

// The publish refuses a closed sprint.
func TestDesignPublishRefusesAClosedSprint(t *testing.T) {
	_, records, one, _ := workspaces(t)
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	ws, err := OpenWork("")
	if err != nil {
		t.Fatal(err)
	}
	items, err := ws.Items()
	if err != nil {
		t.Fatal(err)
	}
	for i := range items {
		if items[i].ID == "demo.1" {
			items[i].Status = work.Closed
		}
	}
	OpenWork = func(string) (work.Store, error) { return worktest.New(items), nil }
	before := gitOut(t, records, "rev-parse", "records")
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "sprint demo.1 is closed; use an open sprint") {
		t.Errorf("a publish for a closed sprint: exit %d %q", code, errs)
	}
	if got := gitOut(t, records, "rev-parse", "records"); got != before {
		t.Error("the refused publish changed records")
	}
}

// A close stopped between its records commit and the drop published the page: a rerun cannot discard it, though the
// draft still names the page and the closing workspace has an uncommitted edit of it; the rerun drops the draft.
func TestARerunAfterAFailedDropCannotDiscardWhatTheClosePublished(t *testing.T) {
	_, records, one, _ := workspaces(t)
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	closeReady(t, records)
	saved := closeDone
	t.Cleanup(func() { closeDone = saved })
	closeDone = func(*design.Closing, string) error { return errors.New("the drop stopped") }
	if _, errs, code := runPM(t, one.Code, "sprint", "close", "demo.1"); code != 1 ||
		!strings.Contains(errs, "the drop stopped") {
		t.Fatalf("the close with a failing drop: exit %d %q", code, errs)
	}
	closeDone = saved
	if got := draftPages(t, records, one); got["design/parser.md"] != "demo.1" {
		t.Fatalf("the failed drop left no draft: %v", got)
	}
	path := filepath.Join(one.Dir, "design/parser.md")
	text := fileText(t, path)
	edit(t, path, "\nP2\n", "\nP2, not committed\n")
	if _, errs, code := runPM(t, one.Code, "sprint", "close", "demo.1", "--discard", "parser", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "--discard parser: a close of sprint demo.1 already published "+
		"records/design/parser.md") {
		t.Errorf("--discard after the stopped close: exit %d %q", code, errs)
	}
	writeFile(t, path, text)
	mustPM(t, one.Code, "sprint", "close", "demo.1")
	if got := draftPages(t, records, one); len(got) != 0 {
		t.Errorf("the rerun left the draft %v", got)
	}
}

// A conflict mark on another page of the sprint, or on this page for another sprint, does not hold the publish of the
// page, though the first holds the close.
func TestDesignPublishIsNotHeldByOtherConflicts(t *testing.T) {
	_, records, one, two := workspaces(t)
	lexerToo(t, records)
	edit(t, filepath.Join(records, "sprints/demo-2.md"), "> Where is the detail?\n\nNone yet.",
		"> Where is the detail?\n\n[Parser](../design/parser.md)")
	run(t, records, "git commit -qam 'sprint two links the parser'")
	mustPM(t, two.Code, "finding", "add", "--sprint", "demo.2", "Two follows.")
	edit(t, filepath.Join(two.Dir, "design/parser.md"), "\nP2\n", "\nP2 by two\n")
	mustPM(t, two.Code, "commit", "-m", "two's parser", "--sprint", "demo.2", "records/design/parser.md")
	edit(t, filepath.Join(two.Dir, "design/lexer.md"), "\nL1\n", "\nL1 by two\n")
	mustPM(t, two.Code, "commit", "-m", "two's lexer", "--sprint", "demo.1", "records/design/lexer.md")
	edit(t, filepath.Join(records, "design/parser.md"), "\nP2\n", "\nP2 on records\n")
	edit(t, filepath.Join(records, "design/lexer.md"), "\nL1\n", "\nL1 on records\n")
	run(t, records, "git commit -qam 'records changes both pages'")
	mustPM(t, two.Code, "finding", "add", "--sprint", "demo.2", "Two follows into conflicts.")
	for _, rel := range []string{"design/parser.md", "design/lexer.md"} {
		if !store.HasMarkers(fileText(t, filepath.Join(two.Dir, rel))) {
			t.Fatalf("the follow left no markers in two's %s", rel)
		}
	}
	mustPM(t, one.Code, "finding", "add", "--sprint", "demo.2", "One follows.")
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "--sprint", "demo.1", "records/design/parser.md")

	mustPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason", "R.")
	if got := gitOut(t, records, "show", "records:design/parser.md"); !strings.Contains(got, "\nP1 by one\n") ||
		!strings.Contains(got, "\nP2 on records\n") {
		t.Errorf("the published page:\n%s", got)
	}
	closeReady(t, records)
	if _, errs, code := runPM(t, one.Code, "sprint", "close", "demo.1"); code != 1 || !strings.Contains(errs,
		"records/design/lexer.md in worktree "+two.Code+" holds the sprint's edit with conflict markers") {
		t.Errorf("the close with the lexer in conflict: exit %d %q", code, errs)
	}
}

// From a drafts/ branch whose worktree is gone, the publish takes the page out of the branch's tree and keeps the
// branch while it holds another page; the publish of the last page deletes it.
func TestDesignPublishFromAGoneWorktreesBranch(t *testing.T) {
	root, records, one, two := workspaces(t)
	lexerToo(t, records, one)
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	edit(t, filepath.Join(one.Dir, "design/lexer.md"), "\nL1\n", "\nL1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's pages", "records/design/parser.md", "records/design/lexer.md")
	run(t, root, "git worktree remove --force --force "+one.Code)
	gone := store.Workspace{Name: "one"}

	mustPM(t, two.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason", "R.")
	if got := gitOut(t, records, "show", "records:design/parser.md"); !strings.Contains(got, "\nP1 by one\n") {
		t.Fatalf("the gone worktree's draft was not published:\n%s", got)
	}
	if got := draftPages(t, records, gone); len(got) != 1 || got["design/lexer.md"] != "demo.1" {
		t.Errorf("drafts/one holds %v; want only the lexer page, for demo.1", got)
	}
	if got := gitOut(t, records, "diff", "--name-only", gone.BaseRef(), gone.Ref()); got != "design/lexer.md" {
		t.Errorf("drafts/one's tree changes %q; want only the lexer page", got)
	}
	mustPM(t, two.Code, "design", "publish", "lexer", "--sprint", "demo.1", "--reason", "R.")
	if got := gitOut(t, records, "branch", "--list", "drafts/*"); strings.Contains(got, "drafts/one") {
		t.Errorf("the emptied branch is kept: %q", got)
	}
}

// The publish's drop fails after its records commit: it says the page is published; a rerun publishes nothing, and
// the sprint's close drops the draft and does not publish the page again.
func TestAFailedDropOfTheEarlyPublishIsFinishedByTheClose(t *testing.T) {
	_, records, one, _ := workspaces(t)
	edit(t, filepath.Join(one.Dir, "design/parser.md"), "\nP1\n", "\nP1 by one\n")
	mustPM(t, one.Code, "commit", "-m", "one's parser", "records/design/parser.md")
	saved := closeDone
	t.Cleanup(func() { closeDone = saved })
	closeDone = func(*design.Closing, string) error { return errors.New("the drop stopped") }
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "the drop stopped; the page is published, so the sprint's close drops "+
		"its drafts") {
		t.Fatalf("the publish with a failing drop: exit %d %q", code, errs)
	}
	closeDone = saved
	page := gitOut(t, records, "show", "records:design/parser.md")
	if !strings.Contains(page, "\nP1 by one\n") {
		t.Fatalf("the page was not published:\n%s", page)
	}
	before := gitOut(t, records, "rev-parse", "records")
	if _, errs, code := runPM(t, one.Code, "design", "publish", "parser", "--sprint", "demo.1", "--reason",
		"R."); code != 1 || !strings.Contains(errs, "change nothing on the records branch") {
		t.Errorf("the rerun: exit %d %q", code, errs)
	}
	if got := gitOut(t, records, "rev-parse", "records"); got != before {
		t.Error("the refused rerun changed records")
	}
	closeReady(t, records)
	before = gitOut(t, records, "rev-parse", "records")
	if out := mustPM(t, one.Code, "sprint", "close", "demo.1"); strings.Contains(out, "published design/parser.md") {
		t.Errorf("the close published the page again: %q", out)
	}
	if got := gitOut(t, records, "diff", "--name-only", before, "records", "--", "design"); got != "" {
		t.Errorf("the close changed %q", got)
	}
	if got := draftPages(t, records, one); len(got) != 0 {
		t.Errorf("one still drafts %v", got)
	}
}
