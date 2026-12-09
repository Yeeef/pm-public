pm now supports Google Antigravity (`agy` CLI, Antigravity 2.0, and Antigravity IDE) alongside Claude Code and Codex.

### Added

- Antigravity session identity, liveness, and worktree tracking: pm resolves `ANTIGRAVITY_CONVERSATION_ID` (and a
  subagent's `rootConversationId` from `ANTIGRAVITY_SOURCE_METADATA`), disambiguates nested runtimes by process
  ancestry, and reads `<appDataDir>/brain/<id>/.system_generated/logs/transcript*.jsonl` for `pm show` and `pm clean`.
- `pm init`, `pm doctor`, `pm upgrade`, and `pm uninstall` manage pm's `"pm"` hook entry in `.agents/hooks.json`,
  preserving any user hooks there.
- `pm prime --hook-json`, `pm hook stop`, and `pm hook owner-request --runtime antigravity` speak Antigravity's
  camelCase hook payloads (`injectSteps` on `SessionStart`, `{"decision": "continue", "reason": ...}` on `Stop`,
  `continuationActive || executionNum > 0` loop guard) and parse Antigravity transcripts for touched records,
  `ask_question` calls, and the stopping turn's final reply.
- `agy -p` (`gemini-3.8-flash-low`) as a judge runtime (`--runtime antigravity`) and day-summary runtime
  (`summary_runtime = "antigravity"`).
- `pm reply wait` backed by the pm service's zero-poll `wait.sock` (`GET /session?id=`), plus a `Stop`-hook waiter
  guard for interactive Antigravity sessions so owner site replies and PR merges wake an idle Antigravity session
  automatically via native background-task reactive wakeup.
