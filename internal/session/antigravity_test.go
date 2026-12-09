package session

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAntigravityRootUsesRootOnlyWhenConversationMatches(t *testing.T) {
	// Subagent: source metadata's conversationId matches the subagent's own id, so rootConversationId applies.
	subMeta := `{"conversationId":"sub-1","rootConversationId":"root-1"}`
	if got := AntigravityRoot("sub-1", subMeta); got != "root-1" {
		t.Errorf("subagent: got %q, want root-1", got)
	}
	// Nested `agy -p`: updates ANTIGRAVITY_CONVERSATION_ID while inheriting parent's ANTIGRAVITY_SOURCE_METADATA.
	if got := AntigravityRoot("nested-2", subMeta); got != "nested-2" {
		t.Errorf("nested agy: got %q, want nested-2", got)
	}
	// Empty or malformed metadata falls back to conversationId.
	if got := AntigravityRoot("conv-1", ""); got != "conv-1" {
		t.Errorf("empty meta: got %q, want conv-1", got)
	}
	if got := AntigravityRoot("conv-1", "{bad"); got != "conv-1" {
		t.Errorf("bad meta: got %q, want conv-1", got)
	}
}

func TestAntigravityLiveAndUses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv(AntigravityAppDataEnv, "")

	const sid = "77b476cb-671d-4266-8037-7b3edc7ef88c"
	if Live(sid) {
		t.Fatal("session live before transcript exists")
	}
	main := filepath.Join(home, "repo")
	wt := filepath.Join(main, ".claude", "worktrees", "wt-a")
	logs := filepath.Join(home, ".gemini", "antigravity-cli", "brain", sid, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	line := fmt.Sprintf(`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":%q,"tool_calls":[{"name":"edit_file","args":{"Path":%q}}]}`,
		now, `"`+filepath.Join(wt, "main.go")+`"`)
	transcript := filepath.Join(logs, "transcript_full.jsonl")
	if err := os.WriteFile(transcript, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !Live(sid) {
		t.Error("session not live after writing transcript_full.jsonl")
	}
	used, err := Uses(main, []string{wt}, ".claude/worktrees")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := used[wt]; !ok || got.Session != sid {
		t.Errorf("Uses: got %+v, want session %s for %s", used, sid, wt)
	}
	// Old transcript is no longer live.
	old := time.Now().Add(-LiveWindow - time.Minute)
	if err := os.Chtimes(transcript, old, old); err != nil {
		t.Fatal(err)
	}
	if Live(sid) {
		t.Error("stale transcript still counted as live")
	}
}

func TestIsAntigravityHeadless(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want bool
	}{
		{"interactive", []string{"agy", "--model", "gemini-3.8-flash-low"}, false},
		{"resume_interactive", []string{"agy", "-c", "--dangerously-skip-permissions"}, false},
		{"short_p", []string{"agy", "--model", "gemini-3.8-flash-low", "-p", "hello"}, true},
		{"long_prompt", []string{"agy", "--prompt", "hello"}, true},
		{"long_prompt_eq", []string{"agy", "--prompt=hello"}, true},
		{"after_dashdash", []string{"agy", "--", "-p"}, false},
		{"other_proc", []string{"bash", "-p"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info := func(pid int) (int, []string, bool) {
				if pid == 10 {
					return 2, []string{"sh", "-c", "pm"}, true
				}
				if pid == 2 {
					return 1, tc.argv, true
				}
				return 0, nil, false
			}
			if got := isAntigravityHeadless(10, info, ""); got != tc.want {
				t.Errorf("argv=%q: got %v, want %v", tc.argv, got, tc.want)
			}
		})
	}

	saved := antigravityHeadless
	t.Cleanup(func() { antigravityHeadless = saved })
	antigravityHeadless = func() bool { return false }
	if got := Inbox("antigravity"); got != AntigravityInbox {
		t.Errorf("interactive Inbox: got %q, want %q", got, AntigravityInbox)
	}
	antigravityHeadless = func() bool { return true }
	if got := Inbox("antigravity"); got != "" {
		t.Errorf("headless Inbox: got %q, want empty", got)
	}
}
