package install

import (
	"reflect"
	"strings"
	"testing"
)

// antigravityDifferences lists every difference between claudeHooks and antigravityHooks, each with its reason.
// Any other difference fails TestClaudeAndAntigravityRunTheSameHooks, and so does a listed difference that is gone.
var antigravityDifferences = map[runtimeDifference]string{
	{"SessionStart", "matcher"}: "Antigravity's SessionStart is a flat handler array with no matcher",
	{"SubagentStart", "commands"}: "Antigravity has no SubagentStart hook event; subagents inherit the root " +
		"session id through ANTIGRAVITY_SOURCE_METADATA.rootConversationId",
	{"SubagentStart", "matcher"}: "Antigravity has no SubagentStart hook event",
	{"PermissionRequest", "commands"}: "Antigravity has no PermissionRequest hook event (PreToolUse runs " +
		"synchronously before a tool's UI dialog, so ask_question cannot wait beside the dialog)",
	{"PermissionRequest", "matcher"}: "Antigravity has no PermissionRequest hook event",
	{"PostToolUse", "commands"}: "Antigravity has no beside-dialog ask_question hook, so PostToolUse does not " +
		"close a raised question need",
	{"PostToolUse", "matcher"}: "Antigravity runs no PostToolUse hook",
	{"Stop", "commands"}: "Antigravity does not raise ask_question as a question need, so Stop runs only " +
		"owner-request and stop (no pm hook ask)",
	{"SessionEnd", "commands"}: "Antigravity has no SessionEnd hook event; interactive-mode files expire via " +
		"pm clean after 24h",
}

func TestClaudeAndAntigravityRunTheSameHooks(t *testing.T) {
	claude, agy := claudeHooks(), antigravityHooks()
	events := append([]string(nil), claude.events...)
	for _, e := range agy.events {
		if !strings.Contains(" "+strings.Join(events, " ")+" ", " "+e+" ") {
			events = append(events, e)
		}
	}
	seen := map[runtimeDifference]bool{}
	for _, e := range events {
		cc, cm := commandsAndMatcher(t, claude, e)
		ac, am := commandsAndMatcher(t, agy, e)
		for what, same := range map[string]bool{"commands": reflect.DeepEqual(cc, ac), "matcher": cm == am} {
			d := runtimeDifference{e, what}
			if same {
				continue
			}
			seen[d] = true
			if _, ok := antigravityDifferences[d]; !ok {
				t.Errorf("%s %s differ, and antigravityDifferences gives no reason: Claude Code %q %v, Antigravity %q %v",
					e, what, cc, cm, ac, am)
			}
		}
	}
	for d := range antigravityDifferences {
		if !seen[d] {
			t.Errorf("%s %s no longer differ: take them out of antigravityDifferences", d.event, d.what)
		}
	}
}

func TestAntigravityHooksPiecePreservesUserHooksAndRemovesCleanly(t *testing.T) {
	p := antigravityHooksPiece()

	// Fresh file: Apply creates {"pm": ...}, Present is true, Remove deletes the file (nil).
	fresh, err := p.Apply(nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := p.Present(&fresh); err != nil || !ok {
		t.Fatalf("fresh Present: %v %v", ok, err)
	}
	if removed, err := p.Remove(fresh); err != nil || removed != nil {
		t.Fatalf("fresh Remove: got %v, %v; want nil", removed, err)
	}

	// Existing file with a user's own named hook: Apply appends "pm", Remove restores byte-for-byte.
	user := userAntigravityHooksIndented
	if ok, err := p.Present(&user); err != nil || ok {
		t.Fatalf("user-only Present: %v %v", ok, err)
	}
	merged, err := p.Apply(&user)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(merged, `"lint-checker"`) || !strings.Contains(merged, `"pm"`) {
		t.Fatalf("merged missing user or pm hook:\n%s", merged)
	}
	if ok, err := p.Present(&merged); err != nil || !ok {
		t.Fatalf("merged Present: %v %v", ok, err)
	}
	restored, err := p.Remove(merged)
	if err != nil || restored == nil || *restored != user {
		t.Fatalf("restored:\n%v\nerr=%v\nwant:\n%s", restored, err, user)
	}
}
