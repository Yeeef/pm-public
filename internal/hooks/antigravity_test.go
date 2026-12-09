package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Yeeef/pm/internal/ask"
)

func TestAntigravityPrimeOutputsInjectStepsAndRefreshesWithConversationID(t *testing.T) {
	log := filepath.Join(t.TempDir(), "env.txt")
	fakeSelf(t, `if [ "$1" = "show" ]; then env | grep -E '^(CLAUDE|CODEX|ANTIGRAVITY)_' | sort > "`+log+`"; echo "shown"; else echo "ok"; fi`)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "leaked-claude")
	t.Setenv("CODEX_SESSION_ID", "leaked-codex")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"other"}`)

	in := `{"hookEventName":"SessionStart","conversationId":"ag-conv-1","cwd":"` + gitDir(t) + `"}`
	var out bytes.Buffer
	if err := CmdPrime(Part{State: true}, true, nouns, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	var got struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if len(got.InjectSteps) != 1 || !strings.Contains(got.InjectSteps[0].SystemMessage.SystemMessage, "shown") {
		t.Fatalf("unexpected injectSteps: %+v", got)
	}
	envBytes, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	envText := string(envBytes)
	if !strings.Contains(envText, "ANTIGRAVITY_CONVERSATION_ID=ag-conv-1") {
		t.Errorf("pm show did not run as ANTIGRAVITY_CONVERSATION_ID=ag-conv-1:\n%s", envText)
	}
	for _, bad := range []string{"CLAUDE_CODE_SESSION_ID=", "CODEX_SESSION_ID=", "ANTIGRAVITY_SOURCE_METADATA="} {
		if strings.Contains(envText, bad) {
			t.Errorf("pm show leaked %s:\n%s", bad, envText)
		}
	}
}

func TestAntigravityStopTouchedAndLoopGuard(t *testing.T) {
	line := `{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"name":"edit_file","args":{"Path":"\"/repo/records/sprints/a-1.md\""}}]}`
	p := transcript(t, line)
	got, err := Touched(p, []string{"sprints/a-1.md", "sprints/other.md"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"sprints/a-1.md"}) {
		t.Errorf("Touched: got %q, want [sprints/a-1.md]", got)
	}

	// Loop guard: both continuationActive and executionNum > 0 must let the stop through.
	for name, ev := range map[string]Event{
		"continuationActive": {"hookEventName": "Stop", "continuationActive": true, "executionNum": float64(0)},
		"executionNum":       {"hookEventName": "Stop", "continuationActive": false, "executionNum": float64(1)},
	} {
		if !isStopActive(ev) {
			t.Errorf("%s: isStopActive = false, want true", name)
		}
	}
	if isStopActive(Event{"hookEventName": "Stop", "continuationActive": false, "executionNum": float64(0)}) {
		t.Error("first stop marked active")
	}
}

func TestAntigravityToolAsksReadsAskQuestion(t *testing.T) {
	user := `{"step_index":0,"type":"USER_INPUT","content":"help"}`
	askLine := `{"step_index":1,"type":"PLANNER_RESPONSE","tool_calls":[{"name":"ask_question","args":{"questions":"[{\"question\":\"Pick A or B?\",\"options\":[\"A\",\"B\"],\"is_multi_select\":false}]"}}]}`
	got := ToolAsks(transcript(t, user, askLine))
	if !reflect.DeepEqual(got, []string{"Pick A or B?"}) {
		t.Errorf("this turn: got %q", got)
	}
	if got := ToolAsks(transcript(t, user, askLine, user)); got != nil {
		t.Errorf("earlier turn: got %q, want nil", got)
	}
}

func TestAntigravityOwnerRequestReadsTranscriptAndReturnsContinue(t *testing.T) {
	dir := gitDir(t)
	tr := transcript(t,
		`{"step_index":0,"type":"USER_INPUT","content":"first"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","content":"Old question?"}`,
		`{"step_index":2,"type":"USER_INPUT","content":"second"}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","content":"Which database should I pick?"}`,
	)
	bin := t.TempDir()
	script := "#!/bin/sh\necho '{\"items\":[{\"quote\":\"Which database should I pick?\",\"kind\":\"decision\",\"match\":null}]}'\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")

	noNeeds := func(string, string) ([]Request, error) { return nil, nil }
	in := `{"hookEventName":"Stop","conversationId":"ag-1","cwd":"` + dir + `","transcriptPath":"` + tr + `","continuationActive":false,"executionNum":0,"terminationReason":"NO_TOOL_CALL"}`
	var out, errb bytes.Buffer
	code, err := HookOwnerRequest(dir, ask.Antigravity, noNeeds, strings.NewReader(in), &out, &errb)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v stderr=%q", code, err, errb.String())
	}
	var verdict block
	if err := json.Unmarshal(out.Bytes(), &verdict); err != nil {
		t.Fatalf("bad JSON %q: %v", out.String(), err)
	}
	if verdict.Decision != "continue" || !strings.Contains(verdict.Reason, "the ask_question tool") {
		t.Errorf("verdict = %+v", verdict)
	}

	// Non-NO_TOOL_CALL termination (e.g. USER_CANCELED) lets stop through without running the judge.
	out.Reset()
	errb.Reset()
	canceled := `{"hookEventName":"Stop","conversationId":"ag-1","cwd":"` + dir + `","transcriptPath":"` + tr + `","continuationActive":false,"executionNum":0,"terminationReason":"USER_CANCELED"}`
	if code, err := HookOwnerRequest(dir, ask.Antigravity, noNeeds, strings.NewReader(canceled), &out, &errb); err != nil || code != 0 || out.Len() != 0 {
		t.Errorf("canceled: code=%d err=%v out=%q errb=%q", code, err, out.String(), errb.String())
	}

	// executionNum > 0 lets stop through without running the judge.
	out.Reset()
	errb.Reset()
	cont := `{"hookEventName":"Stop","conversationId":"ag-1","cwd":"` + dir + `","transcriptPath":"` + tr + `","continuationActive":false,"executionNum":1,"terminationReason":"NO_TOOL_CALL"}`
	if code, err := HookOwnerRequest(dir, ask.Antigravity, noNeeds, strings.NewReader(cont), &out, &errb); err != nil || code != 0 || out.Len() != 0 {
		t.Errorf("continuation: code=%d err=%v out=%q errb=%q", code, err, out.String(), errb.String())
	}
}

func TestAntigravityStopWaiterGuard(t *testing.T) {
	dir := gitDir(t)
	if err := os.MkdirAll(filepath.Join(dir, ".pm", "store", "records"), 0o755); err != nil {
		t.Fatal(err)
	}
	savedWait, savedNeeds, savedHeadless := antigravitySessionWaiting, antigravityOpenNeedIDs, antigravityHeadless
	t.Cleanup(func() {
		antigravitySessionWaiting = savedWait
		antigravityOpenNeedIDs = savedNeeds
		antigravityHeadless = savedHeadless
	})
	antigravityHeadless = func() bool { return false }
	antigravityOpenNeedIDs = func(string, string) ([]string, error) { return []string{"pm-1.1.2"}, nil }

	base := func() Event {
		return Event{
			"hookEventName":      "Stop",
			"conversationId":     "ag-1",
			"cwd":                dir,
			"continuationActive": false,
			"executionNum":       float64(0),
			"terminationReason":  "NO_TOOL_CALL",
		}
	}

	// Open need + no waiter running -> blocks once asking for `pm reply wait` in the background.
	antigravitySessionWaiting = func(context.Context, string, string) (bool, bool) { return false, true }
	var errb bytes.Buffer
	reason, err := StopReason(base(), &errb)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reason, "pm-1.1.2") || !strings.Contains(reason, "pm reply wait") {
		t.Errorf("expected waiter guard block, got %q", reason)
	}

	// Waiter already connected -> lets stop through.
	antigravitySessionWaiting = func(context.Context, string, string) (bool, bool) { return true, true }
	if r, err := StopReason(base(), &errb); err != nil || r != "" {
		t.Errorf("with active waiter: reason=%q err=%v", r, err)
	}

	// Service unreachable (wait.sock absent) -> fails open.
	antigravitySessionWaiting = func(context.Context, string, string) (bool, bool) { return false, false }
	if r, err := StopReason(base(), &errb); err != nil || r != "" {
		t.Errorf("without service: reason=%q err=%v", r, err)
	}

	// Rest of guards with service up and no waiter:
	antigravitySessionWaiting = func(context.Context, string, string) (bool, bool) { return false, true }

	// Abnormal termination -> lets stop through.
	canceled := base()
	canceled["terminationReason"] = "USER_CANCELED"
	if r, err := StopReason(canceled, &errb); err != nil || r != "" {
		t.Errorf("USER_CANCELED: reason=%q err=%v", r, err)
	}

	// Continuation (executionNum > 0) -> lets stop through.
	cont := base()
	cont["executionNum"] = float64(1)
	if r, err := StopReason(cont, &errb); err != nil || r != "" {
		t.Errorf("executionNum=1: reason=%q err=%v", r, err)
	}

	// Headless `agy -p` -> lets stop through.
	antigravityHeadless = func() bool { return true }
	if r, err := StopReason(base(), &errb); err != nil || r != "" {
		t.Errorf("headless: reason=%q err=%v", r, err)
	}
	antigravityHeadless = func() bool { return false }

	// No open needs -> lets stop through.
	antigravityOpenNeedIDs = func(string, string) ([]string, error) { return nil, nil }
	if r, err := StopReason(base(), &errb); err != nil || r != "" {
		t.Errorf("no open needs: reason=%q err=%v", r, err)
	}
}
