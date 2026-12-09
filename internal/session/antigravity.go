package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// The environment variables Antigravity exports to commands a session runs.
const (
	AntigravityEnv           = "ANTIGRAVITY_CONVERSATION_ID" // the running conversation's id
	AntigravitySourceMetaEnv = "ANTIGRAVITY_SOURCE_METADATA" // JSON holding conversationId and rootConversationId
	AntigravityAppDataEnv    = "ANTIGRAVITY_APP_DATA_DIR"    // app data dir holding brain/<id>/.system_generated/logs/
	AntigravityExeEnv        = "ANTIGRAVITY_AGENTAPI_EXE"    // path to the running agy executable
	// AntigravityInbox marks a need raised by an interactive Antigravity session, which wakes on replies and merges via
	// a background `pm reply wait` task on the pm service's wait socket.
	AntigravityInbox = "antigravity-wait"
)

// IsAntigravityInbox reports whether inbox names an Antigravity session's wait-socket route.
func IsAntigravityInbox(inbox string) bool { return inbox == AntigravityInbox }

// AntigravityHeadless reports whether the nearest Antigravity ancestor process was started in non-interactive prompt
// mode (`agy -p` / `--prompt`), where a background `pm reply wait` task would hold the one-shot CLI open.
func AntigravityHeadless() bool { return antigravityHeadless() }

var antigravityHeadless = func() bool {
	return isAntigravityHeadless(os.Getppid(), readProcArgs, strings.TrimSpace(os.Getenv(AntigravityExeEnv)))
}

type procArgsFunc func(pid int) (ppid int, argv []string, ok bool)

func isAntigravityHeadless(pid int, info procArgsFunc, agyExe string) bool {
	for range 64 {
		if pid <= 1 {
			return false
		}
		ppid, argv, ok := info(pid)
		if !ok || len(argv) == 0 {
			return false
		}
		if runtimeOf(pid, argv[0], 0, agyExe) == "antigravity" {
			return hasPromptFlag(argv[1:])
		}
		pid = ppid
	}
	return false
}

func hasPromptFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "-p" || a == "--prompt" || strings.HasPrefix(a, "--prompt=") {
			return true
		}
	}
	return false
}

// readProcArgs reads a process's parent pid and argv: from /proc on Linux, else from ps (macOS).
func readProcArgs(pid int) (int, []string, bool) {
	if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		i := bytes.LastIndexByte(stat, ')')
		if i < 0 {
			return 0, nil, false
		}
		f := strings.Fields(string(stat[i+1:]))
		if len(f) < 2 {
			return 0, nil, false
		}
		ppid, err := strconv.Atoi(f[1])
		if err != nil {
			return 0, nil, false
		}
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			return 0, nil, false
		}
		var argv []string
		for _, part := range bytes.Split(cmdline, []byte{0}) {
			if len(part) > 0 {
				argv = append(argv, string(part))
			}
		}
		return ppid, argv, len(argv) > 0
	} else if _, err := os.Stat("/proc/self/stat"); err == nil {
		return 0, nil, false
	}
	out, err := exec.Command("ps", "-o", "ppid=,args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, nil, false
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 {
		return 0, nil, false
	}
	ppid, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, nil, false
	}
	return ppid, fields[1:], true
}

// antigravityDefaultDirs are the app-data directories Antigravity's three surfaces use under ~/.gemini: the CLI (agy),
// the desktop app (Antigravity 2.0), and the IDE. Checking all three lets a session in another runtime (without
// $ANTIGRAVITY_APP_DATA_DIR set) see a live Antigravity session's claim and worktree uses.
var antigravityDefaultDirs = []string{"antigravity-cli", "antigravity", "antigravity-ide"}

// AntigravityRoot is the root session id for an Antigravity conversation: rootConversationId from
// ANTIGRAVITY_SOURCE_METADATA when its conversationId matches conversationID (a subagent shares its root session's
// id), else conversationID itself. Requiring the match prevents a nested `agy -p` run — which updates
// ANTIGRAVITY_CONVERSATION_ID while inheriting the parent's ANTIGRAVITY_SOURCE_METADATA — from claiming the parent's
// session id.
func AntigravityRoot(conversationID, sourceMeta string) string {
	if conversationID == "" || sourceMeta == "" {
		return conversationID
	}
	var meta struct {
		ConversationID     string `json:"conversationId"`
		RootConversationID string `json:"rootConversationId"`
	}
	if json.Unmarshal([]byte(sourceMeta), &meta) == nil &&
		meta.ConversationID == conversationID && meta.RootConversationID != "" {
		return meta.RootConversationID
	}
	return conversationID
}

// antigravityAppDataDirs is the list of Antigravity app-data directories to search for transcripts:
// $ANTIGRAVITY_APP_DATA_DIR when set, then the three surface directories under ~/.gemini, deduplicated.
func antigravityAppDataDirs() []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	if d := strings.TrimSpace(os.Getenv(AntigravityAppDataEnv)); d != "" {
		add(d)
	}
	if h := home(); h != "" {
		for _, name := range antigravityDefaultDirs {
			add(filepath.Join(h, ".gemini", name))
		}
	}
	return dirs
}

// antigravityTranscripts is the transcript files that may exist for session id across Antigravity's app-data
// directories: brain/<id>/.system_generated/logs/transcript_full.jsonl and transcript.jsonl.
func antigravityTranscripts(id string) []string {
	var out []string
	for _, dir := range antigravityAppDataDirs() {
		logs := filepath.Join(dir, "brain", id, ".system_generated", "logs")
		out = append(out, filepath.Join(logs, "transcript_full.jsonl"), filepath.Join(logs, "transcript.jsonl"))
	}
	return out
}

// antigravityUses scans recent Antigravity transcripts under each app-data directory's brain/ folder and records
// worktree uses on u.
func (u *uses) antigravityUses() error {
	for _, dir := range antigravityAppDataDirs() {
		brain := filepath.Join(dir, "brain")
		var curSession string
		err := recentLines(brain, u.now, func(name string) bool {
			return name == "transcript_full.jsonl" || name == "transcript.jsonl"
		}, func(first bool, path string, line []byte) {
			if first {
				curSession = antigravitySessionOfPath(brain, path)
			}
			if curSession != "" {
				u.antigravityLine(curSession, line)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// antigravitySessionOfPath extracts <id> from <brain>/<id>/.system_generated/logs/transcript*.jsonl.
func antigravitySessionOfPath(brain, path string) string {
	rel, err := filepath.Rel(brain, path)
	if err != nil {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 4 && parts[1] == ".system_generated" && parts[2] == "logs" && sessionID.MatchString(parts[0]) {
		return parts[0]
	}
	return ""
}

// antigravityLine records worktree uses named by tool_calls in one Antigravity transcript line.
func (u *uses) antigravityLine(session string, line []byte) {
	var entry struct {
		Type      string `json:"type"`
		CreatedAt string `json:"created_at"`
		ToolCalls []struct {
			Name string                     `json:"name"`
			Args map[string]json.RawMessage `json:"args"`
		} `json:"tool_calls"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Type != "PLANNER_RESPONSE" || len(entry.ToolCalls) == 0 {
		return
	}
	var calls []byte
	for _, tc := range entry.ToolCalls {
		for _, v := range tc.Args {
			calls = append(append(calls, jsonText(v)...), '\n')
		}
	}
	u.note(session, "", entry.CreatedAt, calls)
}
