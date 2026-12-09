package hooks

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Yeeef/pm/internal/service"
	"github.com/Yeeef/pm/internal/session"
	"github.com/Yeeef/pm/internal/store"
	"github.com/Yeeef/pm/internal/work"
)

// Antigravity hooks use protojson camelCase fields (hookEventName, conversationId, transcriptPath,
// continuationActive, executionNum) and different output envelopes than Claude Code and Codex:
//   - SessionStart outputs {"injectSteps": [{"systemMessage": {"systemMessage": "..."}}]}
//   - Stop outputs {"decision": "continue", "reason": "..."} to continue the turn.
//
// Antigravity's Stop payload carries no assistant reply text (only lastUserInput, terminationReason and
// transcriptPath), so pm hook owner-request reads the last PLANNER_RESPONSE content from transcriptPath.

// isAntigravityEvent reports whether event is an Antigravity hook payload (identified by camelCase hookEventName).
func isAntigravityEvent(event Event) bool {
	name, ok := event["hookEventName"].(string)
	return ok && name != ""
}

// isStopActive reports whether a Stop hook is already running after a previous Stop hook forced continuation.
// Antigravity CLI 1.5.20 leaves continuationActive false while incrementing executionNum (0 on first stop, 1+ on
// continuations), so checking executionNum > 0 prevents an infinite loop.
func isStopActive(event Event) bool {
	if truthy(event["stop_hook_active"]) || truthy(event["continuationActive"]) {
		return true
	}
	if n, ok := event["executionNum"].(float64); ok && n > 0 {
		return true
	}
	return false
}

// eventSessionID extracts the session/conversation id from a hook payload: session_id (Claude Code / Codex) or
// conversationId (Antigravity).
func eventSessionID(event Event) string {
	for _, k := range []string{"session_id", "conversationId"} {
		if s, ok := event[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// eventTranscriptKey returns the transcript path key present in event (preferring subagent transcript first).
func eventTranscriptKey(event Event) string {
	for _, k := range []string{"agent_transcript_path", "transcript_path", "transcriptPath"} {
		if truthy(event[k]) {
			return k
		}
	}
	return ""
}

type antigravitySystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

type antigravityStep struct {
	SystemMessage antigravitySystemMessage `json:"systemMessage"`
}

type antigravityInject struct {
	InjectSteps []antigravityStep `json:"injectSteps"`
}

func antigravityContext(text string) antigravityInject {
	return antigravityInject{
		InjectSteps: []antigravityStep{{SystemMessage: antigravitySystemMessage{SystemMessage: text}}},
	}
}

func continueFor(reason string) block { return block{Decision: "continue", Reason: reason} }

// antigravityLastReply reads the stopping turn's final assistant text from an Antigravity transcript JSONL file.
// Antigravity's Stop hook input omits the assistant's reply text, so no hook event provides it directly.
// It resets on each USER_INPUT line so a turn without an assistant message never re-judges an earlier turn's reply.
func antigravityLastReply(transcript string) (string, error) {
	f, err := os.Open(transcript)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read only
	var last string
	r := bufio.NewReader(f)
	for {
		line, rerr := r.ReadString('\n')
		if strings.Contains(line, `"USER_INPUT"`) || strings.Contains(line, `"PLANNER_RESPONSE"`) {
			var entry struct {
				Type    string `json:"type"`
				Content string `json:"content"`
			}
			if json.Unmarshal([]byte(line), &entry) == nil {
				switch entry.Type {
				case "USER_INPUT":
					last = ""
				case "PLANNER_RESPONSE":
					if entry.Content != "" {
						last = entry.Content
					}
				}
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				return last, nil
			}
			return "", rerr
		}
	}
}

// antigravityToolCalls extracts tool calls from one Antigravity PLANNER_RESPONSE transcript line.
// Antigravity stores each arg value as a JSON-encoded string (e.g. "\"/path/to/file\""), so string values are
// unquoted once when valid JSON strings so path substrings match cleanly.
func antigravityToolCalls(entry map[string]any) []call {
	rawCalls, ok := entry["tool_calls"].([]any)
	if !ok {
		return nil
	}
	var out []call
	for _, item := range rawCalls {
		tc, ok := item.(map[string]any)
		if !ok {
			continue
		}
		var parts []string
		if args, ok := tc["args"].(map[string]any); ok {
			for _, v := range args {
				if s, ok := v.(string); ok {
					var unquoted string
					if json.Unmarshal([]byte(s), &unquoted) == nil {
						parts = append(parts, unquoted)
					} else {
						parts = append(parts, s)
					}
				} else {
					parts = append(parts, dumps(v))
				}
			}
		}
		out = append(out, call{input: strings.Join(parts, "\n")})
	}
	return out
}

// antigravitySessionWaiting, antigravityOpenNeedIDs and antigravityHeadless are package vars so tests can exercise
// the Stop waiter guard without starting a full pm service or a real `agy -p` ancestor.
var (
	antigravitySessionWaiting = service.SessionWaiting
	antigravityOpenNeedIDs    = openNonQuestionNeedIDs
	antigravityHeadless       = session.AntigravityHeadless
)

func openNonQuestionNeedIDs(dir, sid string) ([]string, error) {
	ws, err := dial(dir)
	if err != nil {
		return nil, err
	}
	needs, err := ws.Needs(sid)
	if err := errors.Join(err, ws.Shutdown()); err != nil {
		return nil, err
	}
	var ids []string
	for i := range needs {
		if needs[i].Status != work.Closed && !service.IsQuestion(&needs[i]) {
			ids = append(ids, needs[i].ID)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// antigravityWaitReason checks whether an interactive Antigravity session is stopping with open non-question owner
// requests while no `pm reply wait` background task is connected to the pm service's wait socket. Returns "" when
// not an Antigravity stop, headless (`agy -p`), abnormal termination, service unreachable, a waiter is already
// connected, or no open non-question need exists.
func antigravityWaitReason(event Event, cwd *string, stderr io.Writer) string {
	if !isAntigravityEvent(event) || antigravityHeadless() {
		return ""
	}
	if tr, ok := event["terminationReason"].(string); ok && tr != "" && tr != "NO_TOOL_CALL" {
		return ""
	}
	sid := eventSessionID(event)
	if sid == "" {
		return ""
	}
	dir := ""
	if cwd != nil {
		dir = *cwd
	}
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			return ""
		}
	}
	records, err := store.PathOf(dir)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	waiting, ok := antigravitySessionWaiting(ctx, store.MainOf(records), sid)
	if !ok || waiting {
		return ""
	}
	ids, err := antigravityOpenNeedIDs(dir, sid)
	if err != nil {
		fmt.Fprintf(stderr, "pm hook stop: could not check open requests for reply waiter (%s); letting the stop through\n", err)
		return ""
	}
	if len(ids) == 0 {
		return ""
	}
	return fmt.Sprintf("You have open owner request(s) (%s) and no `pm reply wait` background waiter running. "+
		"Run `pm reply wait` as a background command (WaitMsBeforeAsync: 500, IsDaemon: false) so an owner reply or "+
		"PR merge wakes this session immediately, then end your turn.", strings.Join(ids, ", "))
}
