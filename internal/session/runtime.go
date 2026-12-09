// Package session is which agent session runs pm and which sessions are live: the session's id from the environment
// (Claude Code's, Codex's root thread's, or Antigravity's root conversation's) and the runtime that runs pm, read from
// its ancestry; a session's transcripts (Claude Code's under its config dir, Codex's rollouts under $CODEX_HOME,
// Antigravity's under $ANTIGRAVITY_APP_DATA_DIR and ~/.gemini/antigravity*) and what they say it did.
//
// The files: runtime.go the session from the environment (CLAUDE_CODE_SESSION_ID, Codex's CODEX_SESSION_ID, else
// CODEX_THREAD_ID mapped to its root thread through its rollout, or Antigravity's ANTIGRAVITY_CONVERSATION_ID mapped to
// its root conversation via ANTIGRAVITY_SOURCE_METADATA) and the innermost runtime from the process ancestry when more
// than one is set; antigravity.go Antigravity's root conversation resolution, transcripts and worktree uses; codex.go
// Codex's rollouts and whether pm's session-start hooks ran in a Codex session (CodexHooksRan) and the CODEX_HOME a
// rollout's path lies under; codexhooks.go the warning a pm command gives once per session when they did not; live.go
// a session's liveness and the age of its claim or use (Age); uses.go the worktrees live sessions used, for pm clean;
// mode.go a session's mode, interactive or autopilot, which pm interactive and pm autopilot set and pm hook
// owner-request reads.
package session

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Which agent runtime runs this pm, when the environment names a session of both: Codex inherits the environment of
// whatever started it, so a Codex run from a Claude Code session sees that session's CLAUDE_CODE_SESSION_ID beside its
// own CODEX_SESSION_ID and CODEX_THREAD_ID, and a Claude Code run from Codex the other way round. The innermost runtime is the one running
// pm: the nearest ancestor process that is Claude Code or Codex.

// procInfo is a process's parent pid and argv[0], and whether the process could be read.
type procInfo func(pid int) (ppid int, argv0 string, ok bool)

// runtimeOf is "claude", "codex" or "antigravity" when the process is Claude Code (its pid is $CLAUDE_PID, which
// Claude Code exports to its commands, or its executable is claude, or one of the native installer's
// claude/versions/<version>), Codex (codex, or one of its helpers codex-*), or Antigravity (agy, antigravity,
// antigravity-*, or $ANTIGRAVITY_AGENTAPI_EXE), else "".
func runtimeOf(pid int, argv0 string, claudePID int, agyExe string) string {
	base := filepath.Base(argv0)
	switch {
	case pid == claudePID || base == "claude" || strings.Contains(argv0, "/claude/versions/"):
		return "claude"
	case base == "codex" || strings.HasPrefix(base, "codex-"):
		return "codex"
	case base == "agy" || base == "antigravity" || strings.HasPrefix(base, "antigravity-") ||
		(agyExe != "" && (argv0 == agyExe || base == filepath.Base(agyExe))):
		return "antigravity"
	}
	return ""
}

// innermostRuntime is the runtime of the nearest of pid and its ancestors that is Claude Code, Codex or Antigravity,
// or "" when none is.
func innermostRuntime(pid int, info procInfo, claudePID int, agyExe string) string {
	for range 64 {
		if pid <= 1 {
			return ""
		}
		ppid, argv0, ok := info(pid)
		if !ok {
			return ""
		}
		if r := runtimeOf(pid, argv0, claudePID, agyExe); r != "" {
			return r
		}
		pid = ppid
	}
	return ""
}

// readProc is a process's parent pid and argv[0]: from /proc on Linux, else from ps (macOS).
func readProc(pid int) (int, string, bool) {
	if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		// fields after the command name, which is in parentheses and may hold spaces: the parent pid is field 4
		i := bytes.LastIndexByte(stat, ')')
		if i < 0 {
			return 0, "", false
		}
		f := strings.Fields(string(stat[i+1:]))
		if len(f) < 2 {
			return 0, "", false
		}
		ppid, err := strconv.Atoi(f[1])
		if err != nil {
			return 0, "", false
		}
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			return 0, "", false
		}
		argv0, _, _ := bytes.Cut(cmdline, []byte{0})
		return ppid, string(argv0), true
	} else if _, err := os.Stat("/proc/self/stat"); err == nil {
		return 0, "", false // a /proc without this pid: it is gone
	}
	// comm is the executable's full path on macOS, spaces and all, where command's first word would cut it
	out, err := exec.Command("ps", "-o", "ppid=,comm=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, "", false
	}
	ppidText, path, ok := strings.Cut(strings.TrimSpace(string(out)), " ")
	if !ok {
		return 0, "", false
	}
	ppid, err := strconv.Atoi(ppidText)
	if err != nil {
		return 0, "", false
	}
	return ppid, strings.TrimSpace(path), true
}

// sessionOf is the session that runs this command and its runtime ("claude", "codex" or "antigravity"), from the
// environment's Claude Code session id (claude), Codex's root session id (codexSession) and thread id (codexThread),
// and Antigravity's root conversation id (antigravity): the runtime's that is set, or, when more than one runtime's
// is, the innermost runtime's. With more than one set and no matching runtime among the ancestors it refuses: any of
// them could be this command's, and taking one would hold or answer for another. Codex 0.154 sets CODEX_SESSION_ID,
// its root session's id in a subagent too; an earlier Codex sets only the thread's, which root maps to its root
// thread, so a subagent shares its session's id.
func sessionOf(claude, codexSession, codexThread, antigravity string, innermost func() string,
	root func(string) string) (session, runtime string, err error) {
	codexSet := codexSession != "" || codexThread != ""
	count := 0
	if claude != "" {
		count++
	}
	if codexSet {
		count++
	}
	if antigravity != "" {
		count++
	}
	if count > 1 {
		switch innermost() {
		case "claude":
			if claude != "" {
				return claude, "claude", nil
			}
		case "codex":
			if codexSession != "" {
				return codexSession, "codex", nil
			}
			if codexThread != "" {
				return root(codexThread), "codex", nil
			}
		case "antigravity":
			if antigravity != "" {
				return antigravity, "antigravity", nil
			}
		}
		return "", "", ambiguousError(claude, codexSession, codexThread, antigravity)
	}
	switch {
	case claude != "":
		return claude, "claude", nil
	case codexSession != "":
		return codexSession, "codex", nil
	case codexThread != "":
		return root(codexThread), "codex", nil
	case antigravity != "":
		return antigravity, "antigravity", nil
	}
	return "", "", nil
}

func ambiguousError(claude, codexSession, codexThread, antigravity string) error {
	codex := codexSession
	if codex == "" {
		codex = codexThread
	}
	if claude != "" && codex != "" && antigravity == "" {
		return fmt.Errorf("both a Claude Code session ($%s %s) and a Codex session (%s) are set, and "+
			"no Claude Code or Codex process runs this pm, so pm cannot tell which session this is: unset the one "+
			"that is not this session's ($%s, or $%s and $%s)", ClaudeEnv, claude, codex, ClaudeEnv,
			CodexRootEnv, CodexThreadEnv)
	}
	var sessions, unsets []string
	if claude != "" {
		sessions = append(sessions, fmt.Sprintf("a Claude Code session ($%s %s)", ClaudeEnv, claude))
		unsets = append(unsets, "$"+ClaudeEnv)
	}
	if codex != "" {
		sessions = append(sessions, fmt.Sprintf("a Codex session (%s)", codex))
		unsets = append(unsets, fmt.Sprintf("$%s and $%s", CodexRootEnv, CodexThreadEnv))
	}
	if antigravity != "" {
		sessions = append(sessions, fmt.Sprintf("an Antigravity session ($%s %s)", AntigravityEnv, antigravity))
		unsets = append(unsets, "$"+AntigravityEnv)
	}
	return fmt.Errorf("multiple agent sessions (%s) are set, and no matching agent process runs this pm, so pm "+
		"cannot tell which session this is: unset the ones that are not this session's (%s)",
		strings.Join(sessions, ", "), strings.Join(unsets, ", "))
}

// The environment variables that name a session.
const (
	ClaudeEnv      = "CLAUDE_CODE_SESSION_ID" // Claude Code exports it to every command a session runs
	CodexThreadEnv = "CODEX_THREAD_ID"        // Codex exports it to every command a thread runs
	CodexRootEnv   = "CODEX_SESSION_ID"       // Codex 0.154 exports its root session's id, a subagent's too
)

var innermostOnce = sync.OnceValue(func() string {
	return innermostRuntime(os.Getppid(), readProc, claudePID(), strings.TrimSpace(os.Getenv(AntigravityExeEnv)))
})

// Innermost is the runtime of the nearest Claude Code, Codex or Antigravity ancestor of this process ("claude",
// "codex", "antigravity" or ""), read once.
func Innermost() string { return innermostOnce() }

// Current is this command's agent session and its runtime (sessionOf), from the environment, with innermost as the
// runtime the ancestry names.
func Current(innermost func() string) (session, runtime string, err error) {
	env := func(name string) string { return strings.TrimSpace(os.Getenv(name)) }
	agy := AntigravityRoot(env(AntigravityEnv), env(AntigravitySourceMetaEnv))
	return sessionOf(env(ClaudeEnv), env(CodexRootEnv), env(CodexThreadEnv), agy, innermost, CodexRoot)
}

// claudePID is $CLAUDE_PID, Claude Code's own pid, which it exports to its commands; 0 when unset.
func claudePID() int {
	pid, err := strconv.Atoi(strings.TrimSpace(os.Getenv("CLAUDE_PID")))
	if err != nil {
		return 0
	}
	return pid
}
