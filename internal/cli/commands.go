// Every command, its help, description and arguments, in the order pm --help lists them.

package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/pflag"

	"github.com/Yeeef/pm/internal/ask"
	"github.com/Yeeef/pm/internal/hooks"
	"github.com/Yeeef/pm/internal/search"
)

// chunkNumbers is pm prime --rules's choices: 1 to the number of rules chunks.
func chunkNumbers() []string {
	out := make([]string, len(hooks.Starts))
	for i := range out {
		out[i] = strconv.Itoa(i + 1)
	}
	return out
}

// tree is pm's command tree.
var tree = &command{
	Name:        "pm",
	Description: "pm: the write path for project records, and project actions that touch both records and the work store.",
	Epilog:      "pm runs the pm version the repo pins in .pm/config.toml: another version's release binary, downloaded once; a pin below 0.2.0 (a retired Python release) is refused. pm where names the version running and why.",
	SubDest:     "cmd",
	Subs: []*command{
		{
			Name:        "show",
			Help:        "compact status of open projects for agents, level by level",
			Description: "Project state, level by level. Without a flag, the top level: push failures, tasks other live sessions hold, the site, the repo's pm feedback doc, and per open project a line with each open owner request and undelivered reply. Each level names the command for the next: --project, then --sprint, then --record, then --record with --section. pm show ID [--json] prints one item of any type instead: its fields, holder, blockers, children, needs and comments (pm show ID --help).",
			Args: []arg{
				{Flags: []string{"--json"}, Dest: "json", Kind: switchOn, Help: "every level's data as one JSON object"},
				{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Kind: value, Help: "one open project (its name or id): its goal, owner requests in full, the repo's pm feedback doc, open sprints with their tasks, and last decisions"},
				{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Help: "one sprint's frame, findings and tasks"},
				{Flags: []string{"--record"}, Dest: "record", Metavar: []string{"PATH"}, Kind: value, Help: "the record to read (a path, sprint id or name, project name or design slug); alone, its outline: header ids and each section with its line count"},
				{Flags: []string{"--section"}, Dest: "section", Metavar: []string{"NAME"}, Kind: value, Help: "with --record: print that one section, heading included"},
				{Flags: []string{"--refresh-inbox"}, Dest: "refresh_inbox", Kind: switchOn, Help: "first point this session's open requests at its current inbox ($CLAUDE_CODE_MESSAGING_SOCKET); the session-start hook passes it, since a resumed session binds a new one"},
			},
		},
		{
			Name:        "search",
			Help:        "find earlier sprints, decisions, design sections, docs, tasks and needs on a topic, best first",
			Description: "Find, across every project, the records and items that hold any word of the query, best first. Each sprint, project, design, doc and postmortem record is one document, and so is each task and need (its title, description and close reason); BM25 ranks them over all of them, records and items each against their own mean length, so a record that holds more of the words, and rarer ones, ranks higher wherever in it they fall. A word matches its plural (an s-stemmer: pages finds page); a term with a space, a / or a . (a phrase or a path) must also appear in the record as written. Each hit's line points at its best unit for the query: a ## section of the record (Progress, Decisions and Design pages left out; a doc with none is one unit), a ::: decision block, a ### of a design page's Design, or the item. Prints how many hits hold every word and how many hold some, then one line per hit: kind, date, state, the address pm show --record takes (or the item id) and the unit's first sentence that holds a query word. --kind and --project change no score; ties go newest first. No hit prints one line and exits 0: try other words. Before framing a sprint, search its topic in two or three wordings.",
			Args: []arg{
				{Dest: "words", Metavar: []string{"TERM"}, Arity: many, Kind: value, Help: "the words to find, any of them; quote a phrase"},
				{Flags: []string{"--kind"}, Dest: "kind", Choices: search.Kinds, Kind: repeated, Help: "show only units of this kind: a record whose units of it hold no word is left out (repeatable)"},
				{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Kind: value, Help: "keep only this project's hits (its name or id): its records, design pages and docs, and the items under it"},
				{Flags: []string{"-n", "--limit"}, Dest: "limit", Metavar: []string{"N"}, Kind: value, IsInt: true, Def: "10", Help: "print at most N hits (default 10)"},
			},
		},
		{
			Name:    "day",
			Hidden:  true,
			Help:    "day pages: generated from the day's activity; nobody writes a day record",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "summarize",
					Help:        "generate today's Today summary with claude -p, codex exec or agy -p (summary_runtime); the pm service runs it",
					Description: "Summarize today's activity (what the day page shows, plus the records committed today) into records/days/<today>.summary.json, committed on the records branch; the day page shows it as Today, labelled with the time it was generated. It asks the runtime that summary_runtime in .pm/config.toml names: claude (the default) runs claude -p --model claude-haiku-5-5, codex runs codex exec --model gpt-5.6-luna, antigravity runs agy -p --model gemini-3.8-flash-low; each runs from an empty temp directory with no hooks, no project instructions and no saved session, for at most 180s. Set summary_runtime = \"codex\" or \"antigravity\" in a repo whose machines have that runtime and not Claude Code. Skips when nothing happened today or the activity's digest is unchanged since the last summary. Fails, writing nothing, when the runtime's CLI is missing, fails or times out; it never falls back to another runtime. The pm service runs it every 10 minutes.",
					Args: []arg{
						{Flags: []string{"--dry-run"}, Dest: "dry_run", Kind: switchOn, Help: "print the summary it would write; write nothing"},
					},
				},
			},
		},
		{
			Name:    "finding",
			Help:    "sprint findings",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "add",
					Help:        "append a bullet to a sprint's Findings; the text as one argument, or with --text",
					Description: "Append the finding, as a bullet, to the open sprint's Findings, with its numbers. Give the text as one quoted argument, or as the body: --text=\"…\" for one plain line, or --text-file - <<'EOF' … EOF. Refuses a text that starts with --, which is an option misspelt rather than a finding.",
					Groups:      []bool{false},
					Args: []arg{
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Required: true, Kind: value, Help: "the sprint's id"},
						{Dest: "words", Metavar: []string{"TEXT"}, Arity: many, Kind: value, Help: "the finding, as one quoted argument (words given apart are joined by spaces)"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "the finding instead, read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the finding instead, inline, for one plain line only; backticks, $ or quotes go in --text-file"},
					},
				},
			},
		},
		{
			Name:    "feedback",
			Help:    "feedback on pm itself",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "add",
					Help:        "append an entry to the repo's pm feedback doc; the text with --text",
					Description: "When pm got in the way (a confusing refusal, a missing command, a rule that cost time), say once what happened and what would have helped. Appends a dated entry with this session's id to the repo's one feedback doc, records/docs/pm-feedback.md, creating it on first use; --project, --sprint and --task tag the entry with what it is about. pm show and pm show --project link the doc.",
					Groups:      []bool{false},
					Args: []arg{
						{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Kind: value, Help: "the project the feedback is about"},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Help: "the sprint the feedback is about"},
						{Flags: []string{"--task"}, Dest: "task", Metavar: []string{"ID"}, Kind: value, Help: "the task the feedback is about"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: what happened and what would have helped; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
						{Flags: []string{"--session"}, Dest: "session", Metavar: []string{"ID"}, Kind: value, Help: "the session to record; default: this session's id from the environment"},
					},
				},
			},
		},
		{
			Name:    "decision",
			Help:    "decisions: record one, or ask the owner for one",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "add",
					Help:        "append a decision to a project's or sprint's Decisions",
					Description: "Append a ::: decision block, dated today, to the Decisions of the named project or sprint: the --decision line, then the --reason line. Each is one line, in single quotes (in double quotes the shell runs a `code span` as a command). Choosing the scope: --project NAME if a later sprint must follow it; --sprint ID if it is about this sprint's own work; skip choices cheap to reverse. Source is agent unless --need or --confirmed. With --need, the decision is the owner's answer to that decision need: the block ends 'Answers `<need-id>`.', and the need is closed as answered with the same text unless the owner already closed it. Refuses while the need holds a site reply not delivered yet: read it with pm reply read <id> first.",
					Groups:      []bool{false, true},
					Args: []arg{
						{Flags: []string{"--decision"}, Dest: "decision", Metavar: []string{"TEXT"}, Required: true, Kind: value, Help: "the decision, in one line"},
						{Flags: []string{"--reason"}, Dest: "reason", Metavar: []string{"TEXT"}, Required: true, Kind: value, Help: "why it holds, in one line"},
						{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Kind: value, Group: 2, Help: "a project decision, in this project's record: a later sprint must follow it"},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Group: 2, Help: "a sprint decision, in this sprint's record: it is about this sprint's own work"},
						{Flags: []string{"--until"}, Dest: "until", Kind: value, Help: "a known condition to revisit the decision"},
						{Flags: []string{"--need"}, Dest: "need", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "source=owner: the decision answers this decision need, and closes it if it is open"},
						{Flags: []string{"--confirmed"}, Dest: "confirmed", Kind: switchOn, Group: 1, Help: "source=owner: the owner confirmed it"},
					},
				},
				{
					Name:        "need",
					Help:        "ask the owner for a decision under a sprint or task; its parts as flags",
					Groups:      []bool{true},
					Description: "Raise a decision need under a sprint (--sprint ID) or a task (--task ID). Its parts are flags, one line each, and stdin is not read: one --question, one or more --fact, two or more --option LABEL TEXT, one --cost LABEL TEXT for each option, and one --default LABEL REASON that names the option taken if the owner does not answer. Put each value in single quotes: in double quotes the shell runs a `code span` as a command. pm writes the description in one Markdown layout and refuses fewer than two options, a repeated label, an option without exactly one cost, a cost or default that names no option, and a sentence of more than 25 words. Record the answer with pm decision add --need, or close a small answer with pm need close. After the need is raised, prints pm search's top 5 hits for the words of its title and question, without the sprint or task it is raised under and that task's sprint, labelled possibly related prior work, and the pm search command for more; nothing when none holds them.",
					Args: []arg{
						{Flags: []string{"--question"}, Dest: "question", Metavar: []string{"TEXT"}, Required: true, Kind: repeated, Help: "what the owner decides, as one question"},
						{Flags: []string{"--fact"}, Dest: "fact", Metavar: []string{"TEXT"}, Required: true, Kind: repeated, Help: "a fact the owner needs to decide; repeat it for each fact"},
						{Flags: []string{"--option"}, Dest: "option", Metavar: []string{"LABEL", "TEXT"}, Arity: two, Required: true, Kind: repeated, Help: "a choice: its label (letters and digits) and what it does; repeat it for each option, two or more"},
						{Flags: []string{"--cost"}, Dest: "cost", Metavar: []string{"LABEL", "TEXT"}, Arity: two, Required: true, Kind: repeated, Help: "what the option with this label costs; one for each option"},
						{Flags: []string{"--default"}, Dest: "default", Metavar: []string{"LABEL", "REASON"}, Arity: two, Required: true, Kind: repeated, Help: "the option taken if the owner does not answer, and why"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "the open sprint the decision belongs to"},
						{Flags: []string{"--task"}, Dest: "task", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "the open task the decision belongs to"},
					},
				},
			},
		},
		{
			Name:    "action",
			Help:    "actions: ask the owner to do something (run, apply), or to review a PR (--pr)",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "need",
					Help:        "ask the owner to do something under a sprint or task, or to review a PR (--pr); description with --text",
					Description: "Raise an action under a sprint (--sprint ID) or a task (--task ID). The description (--text) says what to do and why. With --pr it is a PR review instead: every sprint named must be open with its delivery report written (Outcome and 'Against \"Done when\"') and committed; a GitHub PR must target the main branch, as a stacked PR's merge does not reach main (raise the review on the PR that does, or retarget it); another GitHub repo's PR (one whose OWNER/REPO the remote's URL does not name, or any when the remote is not on GitHub) must target that repo's default branch instead, and its review closes once it merges there; the review goes under the first and blocks its close until the PR merges and you close the review with pm need close <id> --reason \"merged as <sha>\"; the site's card links the PR, each sprint's record and delivery report, and the design pages named with --design plus those the sprints' records list, and shows the focus; --text then holds optional extra context. When a design page's covers: match a file this repo's PR changes (GitHub's pull request files API, through gh; a renamed file's old path counts too), it refuses until one of the sprints updated the page and links it in its Design pages, or waived it with pm design unchanged; the review's text then links each covering page. Close it with pm need close once you see it done. An action (not a PR review), once raised, prints pm search's top 5 hits for its title's words, without the sprint or task it is raised under and that task's sprint, labelled possibly related prior work, and the pm search command for more; nothing when none holds them.",
					Groups:      []bool{false},
					Args: []arg{
						{Flags: []string{"--title"}, Dest: "title", Kind: value, Help: "required without --pr; with --pr, default: Review PR #<n>"},
						{Flags: []string{"--task"}, Dest: "task", Metavar: []string{"ID"}, Kind: value, Help: "without --pr: the open task the action belongs to, in place of --sprint; not allowed with --pr"},
						{Flags: []string{"--pr"}, Dest: "pr", Metavar: []string{"URL"}, Kind: value, Help: "the pull request to review; requires --sprint and --focus"},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: repeated, Help: "without --pr: the open sprint the action belongs to (once); with --pr: an open sprint the PR delivers, its report written (repeatable)"},
						{Flags: []string{"--focus"}, Dest: "focus", Kind: value, Help: "with --pr: what to look at first: risky changes, open choices"},
						{Flags: []string{"--design"}, Dest: "design", Metavar: []string{"SLUG"}, Kind: repeated, Help: "with --pr: a design page behind the PR (repeatable, optional)"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "without --pr, required: what the owner should do and why; with --pr, optional extra context; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
			},
		},
		{
			Name:    "need",
			Help:    "needs of any kind: decisions, actions and reviews",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "edit",
					Help:        "rewrite an open action's or decision need's body before the owner replies",
					Description: "Rewrite the body of an open need that holds no reply yet: an action's description (--text), or a decision need's parts, given as pm decision need takes them (--question, --fact, --option, --cost, --default; pm decision need --help), which pm lays out and checks the same way. The title stays. Refuses a closed need, a need that holds a reply (the owner answered the body it had: raise a new need and close this one with pm need close --dropped), and a PR review, whose card pm builds from its PR, sprints and focus.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "need_id", Required: true, Kind: value, Help: "the open need's id"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "an action's new description: what the owner should do and why; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
						{Flags: []string{"--question"}, Dest: "question", Metavar: []string{"TEXT"}, Kind: repeated, Help: "a decision need's question"},
						{Flags: []string{"--fact"}, Dest: "fact", Metavar: []string{"TEXT"}, Kind: repeated, Help: "a decision need's fact; repeat it for each fact"},
						{Flags: []string{"--option"}, Dest: "option", Metavar: []string{"LABEL", "TEXT"}, Arity: two, Kind: repeated, Help: "a decision need's choice; two or more"},
						{Flags: []string{"--cost"}, Dest: "cost", Metavar: []string{"LABEL", "TEXT"}, Arity: two, Kind: repeated, Help: "what the option with this label costs; one for each option"},
						{Flags: []string{"--default"}, Dest: "default", Metavar: []string{"LABEL", "REASON"}, Arity: two, Kind: repeated, Help: "the option taken if the owner does not answer, and why"},
					},
				},
				{
					Name:        "close",
					Help:        "close a need that sets no rule: a decision need with its answer, an action once done, a PR review once merged, or any need as --dropped",
					Description: "Close a need that sets no rule, with --reason; its kind picks the resolution. A decision need closes as no-decision with the owner's answer as the body, as they gave it (--text or --text-file); on a need the owner already closed, only the resolution and the reason (as a comment) are set, and no answer is needed. An answer that sets a rule is recorded with pm decision add --need instead; answers that set no rule: a name, a port, which of two equal files; if you are not sure, record a decision. An action closes as done once you see the owner did it. A PR review closes as done with --reason \"merged as <sha>\" once the PR is on main; a review closed without it, as when its PR merged into a stacked base, takes it later the same way: <sha> must be on the remote's main branch (pm fetches it first), and the old reason stays after the new one. For another GitHub repo's PR (see pm action need), <sha> must be the PR's merge commit into that repo's default branch, as gh gives it, at the close and at the restamp. A session's question closes as dismissed: its answer went to the session that asked. --dropped closes any open need as dismissed instead, with no answer: a [TEST] need, a replaced review, or a decision or action that became moot; pm sprint close skips a dismissed review. Except with --dropped or for a question, it refuses while the need holds a site reply not delivered yet: read it with pm reply read <id> first. If setting a decision need's resolution fails, run it again; it does not repeat the reason.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "need_id", Required: true, Kind: value, Help: "the need's id"},
						{Flags: []string{"--reason"}, Dest: "reason", Required: true, Kind: value, Help: "why it closes, in a sentence: why the answer sets no rule, what showed you the action done (merged as <sha> for a review), or why it is dropped"},
						{Flags: []string{"--dropped"}, Dest: "dropped", Kind: switchOn, Help: "close it as dismissed, with no answer: a [TEST] need, a replaced review, or one that became moot"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "a decision need's answer, as the owner gave it; required for an open decision need; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
			},
		},
		{
			Name:    "reply",
			Help:    "the owner's replies from the site",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "read",
					Help:        "print the owner's replies and reviews' merges that did not reach your session",
					Description: "Print the requests' site replies not yet delivered and their reviews' PR merges not yet reported, with what to do next, and mark them delivered; it does not wait. The pm service pushes each reply and merge into the inbox of the session that raised the request when it can; what it could not deliver (the session had ended, or has no inbox) waits here and is flagged by pm show. Without ids, this session's open requests ($CLAUDE_CODE_SESSION_ID, $CODEX_SESSION_ID or $ANTIGRAVITY_CONVERSATION_ID, as pm task claim takes it); with ids, those, closed ones too.",
					Args: []arg{
						{Dest: "ids", Metavar: []string{"ID"}, Arity: many, Kind: value, Help: "a decision need, action or review (default: this session's)"},
					},
				},
				{
					Name:        "wait",
					Help:        "wait for an owner reply or PR merge on any open request of this session, then print it",
					Description: "Block on the pm service's wait socket until any open request raised by this session has an undelivered site reply or an unreported PR merge, then print it and mark it delivered (as pm reply read does). Designed to run as a background command in Antigravity, where a finishing background command wakes an idle session. Uses $CLAUDE_CODE_SESSION_ID, $CODEX_SESSION_ID or $ANTIGRAVITY_CONVERSATION_ID.",
				},
				{
					Name: "add",
					Help: "the owner's answer to an open need, at a shell, as a reply on the site writes; the answer with --text",
					Store: &storeCommand{
						usage: "reply add ID (--text TEXT | --text-file FILE)",
						about: "The owner's answer to an open need, at a shell: a reply, as a reply on the site writes. The need stays open; the session that raised it reads the reply and records it, which closes the need.",
						flags: func(fs *pflag.FlagSet) { textFlags(fs, "the answer") },
						id:    "the open need's id",
						run:   replyAdd,
					},
				},
			},
		},
		{
			Name:    "doc",
			Help:    "free-form dated docs",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:   "new",
					Help:   "create records/docs/<today>-<slug>.md; body with --text",
					Groups: []bool{true, false},
					Args: []arg{
						{Dest: "slug", Required: true, Kind: value, Help: "what the doc is for, lowercase words joined by '-'"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "the sprint the doc belongs to"},
						{Flags: []string{"--task"}, Dest: "task", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "the task the doc belongs to"},
						{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Kind: value, Group: 1, Help: "the project the doc belongs to"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 2, Help: "required: the doc's Markdown body; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 2, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "rename",
					Help:        "rename a doc, its slug or title or both, and rewrite every record's links to it",
					Description: "Rename a doc in one records commit: --to moves records/docs/<date>-<slug>.md to records/docs/<date>-<new>.md (the date prefix stays), --title sets its title: header; give one or both. Every record's Markdown link to the doc (../docs/<name>.md, or <name>.md beside it; .html too; anchors and link titles kept; none in code) is rewritten to the new name, and a link whose text is the old title takes the new one. Old URLs get no redirect. The repo's feedback doc is not renamed.",
					Args: []arg{
						{Dest: "slug", Metavar: []string{"doc"}, Required: true, Kind: value, Help: "the doc: records/docs/<date>-<slug>.md, <date>-<slug>, or <slug> when one doc has it"},
						{Flags: []string{"--to"}, Dest: "to", Metavar: []string{"NEW_SLUG"}, Kind: value, Help: "the new slug, lowercase words joined by '-', without the date"},
						{Flags: []string{"--title"}, Dest: "title", Kind: value, Help: "the new title"},
					},
				},
			},
		},
		{
			Name:    "design",
			Help:    "design pages: create or rename one, record why one stays as it is, or publish one's draft early",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "new",
					Help:        "create records/design/<slug>.md with every template section",
					Description: "Create a design page with every section of the template, each with its prompt line and \"None yet.\"; then edit it by hand. A page covers one area and holds its final state; decisions and plans go in the project or sprint record. Put no date in the slug. When a page grows to cover several areas, split it into sub pages and keep a short summary per area linking them. Name the code the page is about in its header, covers: [internal/records/**, prime.md]: path patterns relative to the repo root (doublestar globs: * within one path segment, ** as a whole segment for any depth). pm check fails on a pattern that matches no tracked file; pm action need --pr and pm sprint close refuse a PR that changes a covered file until the sprint updates the page or runs pm design unchanged.",
					Args: []arg{
						{Dest: "slug", Required: true, Kind: value, Help: "what the design is, lowercase words joined by '-'"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Required: true, Kind: value, Help: "the project the design belongs to"},
					},
				},
				{
					Name:        "rename",
					Help:        "rename a design page, its slug or title or both, and rewrite every record's links and waivers to it",
					Description: "Rename a design page in one records commit: --to moves records/design/<slug>.md to records/design/<new>.md, --title sets its title: header; give one or both. Every record's Markdown link to the page (../design/<slug>.md, or <slug>.md from another design page; .html too; anchors and link titles kept; none in code) is rewritten to the new slug, a link whose text is the old title takes the new one, and each pm design unchanged waiver of the page names the new slug. Old URLs get no redirect. Refused while an open PR review need names the page (pm action need --design): close or dismiss it first.",
					Args: []arg{
						{Dest: "slug", Required: true, Kind: value, Help: "the design page's slug (records/design/<slug>.md)"},
						{Flags: []string{"--to"}, Dest: "to", Metavar: []string{"NEW_SLUG"}, Kind: value, Help: "the new slug, lowercase words joined by '-'"},
						{Flags: []string{"--title"}, Dest: "title", Kind: value, Help: "the new title"},
					},
				},
				{
					Name:        "unchanged",
					Help:        "record why a design page stays as it is although the sprint's PR changes code it covers",
					Description: "Record, as a sprint decision of source agent, that the design page stays as it is for the sprint's code changes, and why. pm action need --pr and pm sprint close refuse a PR that changes a file a design page covers (its covers: header) until one of the PR's sprints either updated the page (its draft for the sprint, which pm commit makes in a worktree's records workspace, or a records commit of it since the sprint opened, and a link to it in the sprint record's Design pages section) or recorded this. pm sprint close --discard records the same for a page whose draft it drops. Use it when the change leaves what the page says true; when it does not, edit the page to the new state instead.",
					Args: []arg{
						{Dest: "slug", Required: true, Kind: value, Help: "the design page's slug (records/design/<slug>.md)"},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Required: true, Kind: value, Help: "the open sprint whose PR changes the covered code"},
						{Flags: []string{"--reason"}, Dest: "reason", Required: true, Kind: value, Help: "why the page stays true, in one line"},
					},
				},
				{
					Name:        "publish",
					Help:        "publish an open sprint's drafts of one design page before the sprint's close",
					Description: "Publish the sprint's drafts of one design page now, as pm sprint close publishes them, and record why as a sprint decision of source agent, in one records commit. It takes the page's drafts for the sprint from every worktree's records workspace, every drafts/ branch of the clone and the other clones' drafts, fetched first, and drops the page from them; the sprint's other pages stay drafts. It is refused when the sprint is closed or has no draft of the page, while this worktree's records workspace has uncommitted edits to it, on an overlap or a conflict as the close refuses one, and while a covers pattern of the page matches no file on the remote's main. The page counts as updated in the sprint for the design-page gate; a later edit of it in the sprint is a new draft, published at the close.",
					Args: []arg{
						{Dest: "slug", Required: true, Kind: value, Help: "the design page's slug (records/design/<slug>.md)"},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Required: true, Kind: value, Help: "the open sprint whose drafts of the page to publish"},
						{Flags: []string{"--reason"}, Dest: "reason", Required: true, Kind: value, Help: "why the page cannot wait for the sprint's close, in one line"},
					},
				},
			},
		},
		{
			Name:    "postmortem",
			Help:    "incident postmortems",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "new",
					Help:        "create records/postmortems/<today>-<slug>.md with every template section",
					Description: "Create a postmortem with every section of the template, each with its prompt line and \"None yet.\"; then write it by hand. Due for an incident that cost more than a day, or broke other sessions or the owner's view. Write it once the incident is fixed.",
					Groups:      []bool{true},
					Args: []arg{
						{Dest: "slug", Required: true, Kind: value, Help: "what broke, lowercase words joined by '-'"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "the sprint the incident hit, open or closed"},
						{Flags: []string{"--project"}, Dest: "project", Metavar: []string{"NAME"}, Kind: value, Group: 1, Help: "the project the incident hit"},
					},
				},
			},
		},
		{
			Name:    "project",
			Help:    "projects",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "open",
					Help:        "create a project epic and record; Goal with --text",
					Description: "Create a project epic and its record, with the Goal from --text. The owner confirms the goal in their own words before you open the project; a request from the owner that states the goal confirms it.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "project", Required: true, Kind: value, Help: "the project's name"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: the project's Goal; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "close",
					Help:        "close a project epic at the committed records",
					Description: "Close a project epic at the committed records. Close every sprint first. Write the record's '## Outcome' first, by hand: the results against the goal in numbers, what was learned, what was retired, and links to the sprints' delivery reports.",
					Args: []arg{
						{Dest: "project", Required: true, Kind: value, Help: "the project's name"},
					},
				},
				{
					Name:        "reopen",
					Help:        "set a closed project open again; reason with --text",
					Description: "Set a closed project open again: its work-store epic first, then one records commit that puts the record's '## Outcome' back to 'Not closed yet.', so the next pm project close needs a fresh one (the old text stays in git history), and adds the reopen, with the close reason it had, as a decision to the project's Decisions: source=agent, or source=owner with --confirmed. When the records step fails, the epic is closed again with its old close reason, at a new close time. The reason (--text) states why, on at least two lines. Refuses a project that is open. Its sprints stay closed; pm sprint reopen reopens one, or pm sprint open adds one.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "project", Required: true, Kind: value, Help: "the project's name"},
						{Flags: []string{"--confirmed"}, Dest: "confirmed", Kind: switchOn, Help: "source=owner: the owner asked for the reopen"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: why the project reopens, on at least two lines; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "edit",
					Help:        "rename a project, open or closed; reason with --text",
					Description: "Give a project, open or closed, a new title: its work-store title, and its record's title header, in one records commit that also adds the rename, from the work store's old title, as a decision to the project's Decisions: source=agent, or source=owner with --confirmed. The work store is written first; when the records step fails, the old title is put back. The project's name, record path and links stay as they are. The reason (--text) states why, on at least two lines. Refuses an empty title, and a title that both the work store and the record's header hold already; a header edited by hand to the new title while the work store still holds the old one (the drift pm check names) is renamed as any other.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "project", Required: true, Kind: value, Help: "the project's name"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value, Help: "the new title"},
						{Flags: []string{"--confirmed"}, Dest: "confirmed", Kind: switchOn, Help: "source=owner: the owner asked for the rename"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: why the title changes, on at least two lines; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
			},
		},
		{
			Name:    "sprint",
			Help:    "sprints",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "open",
					Help:        "create a sprint epic and record; frame with --text ('## Goal', '## Scope' with **In:**/**Out:**, '## Done when')",
					Description: "Create a sprint epic and its record from the frame, then print the design pages the project's record lists: slug, title and link, or missing for a slug no design page has; last, the line prior work: pm search <topic>. Then pm search's top 5 hits for the title's words, labelled possibly related prior work, and the pm search command for more; nothing when no record or item holds any of them, and one line naming the error when the search fails, since the sprint is open.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "project", Required: true, Kind: value, Help: "project record name, e.g. pm-harness"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: the frame, '## Goal', '## Scope' and '## Done when' sections; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "close",
					Help:        "close a sprint epic once its report is written, every task is closed and each PR review is closed as merged",
					Description: "Close a sprint epic at the committed records. Refuses until the Delivery report is written and every task is closed, and each PR review naming the sprint is closed with pm need close <id> --reason \"merged as <sha>\" once its PR is on main; it asks GitHub only for the files each of this repo's PRs changes, and refuses, as pm action need --pr does, while a design page covering one is neither updated nor waived with pm design unchanged (with --merged and no --pr, the files a merge commit brought against its first parent; a commit with one parent, a squash or rebase merge, is refused there, as its delivery cannot be told, so give --pr). A PR an agent merged has no review: --merged SHA [--pr URL] gives its merge commit, which must be on the remote's main branch (pm fetches it first), and stamps 'Merged as <sha>.' ('Merged as <sha> (PR #N).' with --pr); with another GitHub repo's PR as --pr (see pm action need), SHA must be its merge commit into that repo's default branch, as gh gives it, and the stamp names it OWNER/REPO#N, as a review's close does; it refuses a sprint that holds a PR review, whose close stamps the merge instead. Then it publishes the sprint's design pages: every page a draft commit of this clone tags with the sprint (pm commit drafts them in a worktree's records workspace), from every worktree and every drafts/ branch whose worktree is gone, merged onto the records branch. It refuses, changing nothing, while this worktree's records workspace has uncommitted edits to a page the sprint links; while a draft overlaps what the records branch published since the draft's base, or another draft of the sprint, naming the commits or the branch and the fix (a pm write in that worktree brings the records branch in, leaving conflict markers to resolve and pm commit); and while a page to publish has a covers: pattern that matches no file on the remote's main (fetched): fix the pattern, or merge the PR that adds the file first. --discard SLUG --reason \"…\" drops the sprint's drafts of that page instead, puts back this workspace's uncommitted edits to it, and records the reason as pm design unchanged does; repeat both for several pages. One records commit then holds the pages, the 'Merged as' stamp in the Outcome for each review, and the waivers; the drafts lose the published pages, a drafts/ branch with no worktree left empty is deleted, and the close reason names the commit. A sprint with no PR publishes the same way. Run again after a stop, it finds nothing left to publish. Only the Outcome's first paragraph becomes the close reason.",
					Args: []arg{
						{Dest: "sprint_id", Required: true, Kind: value, Help: "the sprint's id"},
						{Flags: []string{"--merged"}, Dest: "merged", Metavar: []string{"SHA"}, Kind: value, Help: "the merge commit of the sprint's PR, merged with no PR review: a commit on the remote's main branch, or another repo's PR's merge commit"},
						{Flags: []string{"--pr"}, Dest: "pr", Metavar: []string{"URL"}, Kind: value, Help: "with --merged: the merged pull request, named in the stamp"},
						{Flags: []string{"--discard"}, Dest: "discard", Metavar: []string{"SLUG"}, Kind: repeated, Help: "a design page whose drafts for the sprint are dropped, not published; one --reason with each"},
						{Flags: []string{"--reason"}, Dest: "reason", Kind: repeated, Help: "with --discard: why the page stays as it is, in one line"},
					},
				},
				{
					Name:        "edit",
					Help:        "rename an open sprint; reason with --text",
					Description: "Give an open sprint a new title: its work-store title, which keeps its 'Sprint <n>: ' prefix, and its record's title header, in one records commit that also adds the rename as a source=agent decision to the sprint's Decisions. The work store is written first; when the records step fails, the old title is put back. The reason (--text) states why, on at least two lines. Refuses a closed sprint, an unchanged title, and a title that carries its own 'Sprint <n>: ' prefix. A scope change is still a sprint decision.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "sprint_id", Required: true, Kind: value, Help: "the sprint's id"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value, Help: "the new title, without 'Sprint <n>: '"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: why the title changes, on at least two lines; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "move",
					Help:        "move an open sprint, with its tasks, frame, decisions and findings, to another open project; reason with --text",
					Description: "Move an open sprint to another open project. Its id stays, so its tasks, needs and holders stay as they are and the old id shows the sprint in its new place; it takes the project's next sprint number, and its record moves to records/sprints/<project>-<number>.md. The work store is written first: the new parent and number, and a move note on the sprint that keeps its old project and number, so the old project never reuses that number and the old record path still finds the record. Then one records commit renames the record and adds the move as a source=agent decision to both projects' records. If the records step fails or is cut short, run the same command again: it finds the move in the work store and writes the records step alone, with the reason and the date (UTC) the move note holds, so a rerun on a clone whose records have not yet synced another clone's finished step writes that same step, which the records sync then drops. The reason (--text) states why, on at least two lines. Refuses a closed sprint, a closed project, the project the sprint is in, and a move to another project while the last move's records step has not run.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "sprint_id", Required: true, Kind: value, Help: "the sprint's id"},
						{Flags: []string{"--to"}, Dest: "to", Metavar: []string{"PROJECT"}, Required: true, Kind: value, Help: "the open project the sprint moves to, by record name, e.g. pm-harness"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: why the sprint moves, on at least two lines; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "reopen",
					Help:        "set a closed sprint open again; reason with --text",
					Description: "Set a closed sprint open again: its work-store epic first, then one records commit that puts the record's '## Delivery report' back to 'Not closed yet.' in both parts, so the next pm sprint close needs a fresh report (the old one stays in git history), and adds the reopen, with the close reason it had, as a decision to the sprint's Decisions: source=agent, or source=owner with --confirmed. When the records step fails, the epic is closed again with its old close reason, at a new close time. The reason (--text) states why, on at least two lines. Refuses a sprint that is open, and a sprint whose project is closed: reopen the project first with pm project reopen. Its tasks stay closed; add new work with pm task add.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "sprint_id", Required: true, Kind: value, Help: "the sprint's id"},
						{Flags: []string{"--confirmed"}, Dest: "confirmed", Kind: switchOn, Help: "source=owner: the owner asked for the reopen"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: why the sprint reopens, on at least two lines; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
			},
		},
		{
			Name:    "task",
			Help:    "tasks inside open sprints",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "add",
					Help:        "create a task in an open sprint, or a sub-task (--task); description with --text (optional)",
					Description: "Create a task in an open sprint. pm task add --task TASK --title TITLE, in place of --sprint, adds a sub-task under the open task TASK instead (pm task add --task TASK --help).",
					Groups:      []bool{true, false},
					Args: []arg{
						{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Group: 1, Help: "the open sprint's id"},
						{Flags: []string{"--task"}, Dest: "task", Metavar: []string{"TASK"}, Kind: value, Group: 1, Help: "the open task a sub-task is a part of, in place of --sprint (pm task add --task TASK --help)"},
						{Flags: []string{"--title"}, Dest: "title", Required: true, Kind: value},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 2, Help: "optional: the task's description; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 2, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name:        "close",
					Help:        "close a task with a reason naming its commit, or drop it",
					Description: "Close a task as done, with a required --reason saying what was done. The reason ends with what holds the work: '(commit <hash>)' for HEAD if it was committed after the task started, else the --commit given: a commit of this repo, OWNER/REPO@SHA for another repo's commit, or a PR URL, the last two resolved with gh; one that does not resolve, or a PR closed without merging, is refused. Without --commit, a warning when HEAD is older than the task or the working tree has uncommitted changes. --dropped closes it as not done instead (resolution dismissed, shown as dropped and left out of a sprint's task counts), with a required --reason and no commit; a task it blocks no longer waits on it. Refuses a task that another live session holds, as pm task claim does; that session closes it or releases it with pm task release.",
					Args: []arg{
						{Dest: "task_id", Required: true, Kind: value, Help: "the task's id"},
						{Flags: []string{"--reason"}, Dest: "reason", Kind: value, Help: "required: what was done; with --dropped, why it is not done"},
						{Flags: []string{"--commit"}, Dest: "commit", Metavar: []string{"REF"}, Kind: value, Help: "what holds the work: a commit of this repo, OWNER/REPO@SHA or a PR URL (default: HEAD, if newer than the task)"},
						{Flags: []string{"--dropped"}, Dest: "dropped", Kind: switchOn, Help: "close it as not done: no commit, a reason required"},
					},
				},
				{
					Name:        "claim",
					Help:        "claim a task for this agent session",
					Description: "Claim an open task: make the session (--session, else $CLAUDE_CODE_SESSION_ID, Codex's $CODEX_SESSION_ID or $CODEX_THREAD_ID's root thread, or Antigravity's $ANTIGRAVITY_CONVERSATION_ID's root conversation; with more than one runtime's set, that of the nearest Claude Code, Codex or Antigravity process pm runs under) its holder, with the time. Refuses when another live session holds it: one whose transcript was written in the last 30 minutes. A subagent shares its session's id, so it may claim what its session holds. Refuses in the main checkout, since agents change code only in a worktree of their own, and says how to make one. On the session's first claim in the task's sprint (no other task there held or closed by it; for a task directly under a project, in the project), prints the design pages the sprint's record, then the project's, list: slug, title and link, or missing for a slug no design page has; last, the line prior work: pm search <topic>.",
					Args: []arg{
						{Dest: "task_id", Required: true, Kind: value, Help: "the task's id"},
						{Flags: []string{"--session"}, Dest: "session", Metavar: []string{"ID"}, Kind: value, Help: "the session to record; default: this session's id from the environment"},
					},
				},
				{
					Name:        "move",
					Help:        "move a task to another open sprint, or into a sprint from directly under a project; reason with --text",
					Description: "Move an open task to another open sprint and record the scope change as a source=agent decision in the sprint it leaves. A task filed directly under a project (the site's Not in a sprint) moves into one of that project's open sprints, and the decision records the scope added in the sprint it joins. The reason (--text) states why, on at least two lines.",
					Groups:      []bool{false},
					Args: []arg{
						{Dest: "task_id", Required: true, Kind: value, Help: "the task's id"},
						{Flags: []string{"--to"}, Dest: "to", Metavar: []string{"SPRINT_ID"}, Required: true, Kind: value, Help: "the open sprint the task moves to"},
						{Flags: []string{"--text-file"}, Dest: "text_file", Metavar: []string{"PATH"}, Kind: value, Group: 1, Help: "required: why the task moves, on at least two lines; read from PATH, or with - from stdin as a quoted heredoc: --text-file - <<'EOF' … EOF"},
						{Flags: []string{"--text"}, Dest: "text", Kind: value, Def: "", Group: 1, Help: "the same body inline, for one plain line only; several lines, backticks, $ or quotes go in --text-file"},
					},
				},
				{
					Name: "ready",
					Help: "list the tasks an agent can claim now",
					Store: &storeCommand{
						usage: "task ready [--sprint ID] [--json]",
						about: "The tasks an agent can claim now: open, under open ancestors, held by no live session, with no open blocker of their own or an ancestor's. By sprint number, then id; tasks directly under a project last. A task whose holder is not live is ready and marked a stale holder; pm task claim takes it over.",
						flags: func(fs *pflag.FlagSet) {
							fs.String("sprint", "", "only the tasks under this sprint")
							fs.Bool("json", false, "the ready tasks as a JSON array of items")
						},
						run: taskReady,
					},
				},
				{
					Name: "edit",
					Help: "set a task's title or description; description with --text",
					Store: &storeCommand{
						usage: "task edit ID [--title TITLE] [--text TEXT | --text-file FILE]",
						about: "Set a task's title, its description (the body: --text, or --text-file - <<'EOF' … EOF), or both. A scope change is still pm task move or a sprint decision.",
						flags: func(fs *pflag.FlagSet) {
							fs.String("title", "", "the new title")
							textFlags(fs, "the new description")
						},
						id:  "the task's id",
						run: taskEdit,
					},
				},
				{
					Name: "release",
					Help: "clear the holder of a task this session holds",
					Store: &storeCommand{
						usage: "task release ID",
						about: "Clear the holder of a task this session ($CLAUDE_CODE_SESSION_ID, $CODEX_SESSION_ID or $CODEX_THREAD_ID, as pm task claim takes it) holds.",
						id:    "the task's id",
						run:   taskRelease,
					},
				},
			},
		},
		{
			Name:    "dep",
			Help:    "dependencies: what an item waits on",
			SubDest: "sub",
			Subs: []*command{
				{
					Name: "add",
					Help: "make an item, and every task under it, wait until a blocker closes",
					Store: &storeCommand{
						usage: "dep add ID --on BLOCKER",
						about: "BLOCKER blocks ID: ID, and every task under it, waits until BLOCKER closes. Refuses a blocker that does not exist and a cycle over blocked_by, ancestors included.",
						flags: onFlag,
						id:    "the item that waits",
						run:   func(c *storeCall) error { return dep(c, true) },
					},
				},
				{
					Name: "rm",
					Help: "remove a blocker",
					Store: &storeCommand{
						usage: "dep rm ID --on BLOCKER",
						about: "BLOCKER no longer blocks ID.",
						flags: onFlag,
						id:    "the item that waits",
						run:   func(c *storeCall) error { return dep(c, false) },
					},
				},
			},
		},
		{
			Name:    "comment",
			Help:    "notes on items",
			SubDest: "sub",
			Subs: []*command{
				{
					Name: "add",
					Help: "add a note to an item; the note with --text",
					Store: &storeCommand{
						usage: "comment add ID (--text TEXT | --text-file FILE)",
						about: "Add a note to an item: --text, or --text-file - <<'EOF' … EOF. Its author is this session, or owner when no session runs the command.",
						flags: func(fs *pflag.FlagSet) { textFlags(fs, "the note") },
						id:    "the item's id",
						run:   commentAdd,
					},
				},
			},
		},
		{
			Name:    "record",
			Help:    "records on the served site",
			SubDest: "sub",
			Subs: []*command{
				{
					Name:        "link",
					Help:        "print a record's page URL on the served site; the only link to give for a record",
					Description: "Print the URL of a record's page on the site the pm service serves on localhost:$PORT (default: the installed service's port, else the port in .pm/config.toml), printed with the repo's site_url instead when .pm/config.toml sets one; --local prints the localhost URL even then, for a check on this machine that the public site's login would stop (a headless browser). The pm service's pages follow the records within 10 s and state their data's age, so no render step is needed. Fails with the command that fixes it when nothing serves there, or when what answers is not the pm service for this store.",
					Args: []arg{
						{Dest: "target", Required: true, Kind: value, Help: "a sprint or project id, a sprint name (<project>-<n>), a project name, a design slug, or a record path (records/<…>.md; records/ and .md optional)"},
						{Flags: []string{"--local"}, Dest: "local", Kind: switchOn, Help: "print http://127.0.0.1:<port>/…, the URL the service answers on here, even when site_url is set"},
					},
				},
			},
		},
		{
			Name:        "check",
			Help:        "check that every record renders with the work store, writing nothing; the check before a commit, and the one pm commit runs",
			Description: "Check that every record renders with the work store, writing nothing; pm commit runs the same check. In a worktree with a records workspace it checks the published records with this workspace's drafts over them. It names each project record, open or closed, whose title header differs from its work-store title, on a line of its own after the design report, with the pm project edit --title, quoted for the shell, that carries the header's title to the work store (it takes the reason as its body, as every rename does); this is a report, and neither pm check nor pm commit fails on it. It lists the tracked source files no design page covers: those the path patterns of design_sources in .pm/config.toml match (e.g. design_sources = [\"internal/**\", \"prime.md\"]; unset, no list), and fails on a design_sources pattern that matches no tracked file. It fails on a design page's covers: pattern that matches no file where the page holds it: a published page's on the remote's main (its remote-tracking branch, fetched when a pattern matches nothing there), since a page publishes at its sprint's close once its code is on main; a draft page's in this worktree's tracked files. A published pattern main lacks while a draft of the page in this clone no longer holds it (a merged PR removed the file, its sprint not closed yet) does not fail: it is listed as waiting on that sprint's close, naming the sprint. A drafts/ branch pm cannot read (a commit made by hand) is named in a warning and left out. A malformed pattern fails.",
		},
		{
			Name:   "sync",
			Hidden: true,
			Help:   "sync the work store with the remote now, as the pm service does every 10 minutes",
			Store: &storeCommand{
				usage: "sync",
				about: "Sync the work store with the repo's remote now: the pm service pulls, resolves conflicts by the merge rules and pushes, as it does every 10 minutes. A conflict no rule settles fails, names the item and field, and leaves the store as it was.",
				run:   syncNow,
			},
		},
		{
			Name:        "service",
			Help:        "the pm service: one background process per clone serves the site, syncs the work store and pushes the records branch every 10 minutes",
			Description: "The pm service: one supervised background process per clone, `pm service run` in the main checkout. It\nholds the work store, which every pm command reaches through its socket, .pm/run/work.sock, and serves the\nsite live from the records store and the work store (a page is at most 10 s behind them), delivers\nthe owner's site replies and reviewed PRs' merges (GitHub polled every 60 s) into the sessions that\nraised them, and syncs the work store, pushes today's summary and the records branch every\n600 s, the first push 600 s after it starts. Sessions push neither.\n\nSupervisor: it starts the service at login and again after a crash. A launchd agent with KeepAlive on\nmacOS (~/Library/LaunchAgents/local.pm.<dir>.<hash>.plist); a systemd user service with Restart=always\non Linux ($XDG_CONFIG_HOME/systemd/user/local.pm.<dir>.<hash>.service, ~/.config by default). On a\nmachine with neither there is no service, and install refuses.\n\nUnit: runs the installed pm (`<bin dir>/pm service run`, the bin dir $PM_BIN_DIR, else ~/.local/bin; pm init\ncopies pm there) in the main checkout, with the PATH install ran with (git must be on it, and uv\nfor a Python pin) and PORT. The installed pm runs the version the main checkout pins: another Go version's release binary, a Python version\nthrough uv.\n\nPort: $PORT, else the installed unit's port, else `port` in .pm/config.toml. Installing again keeps the unit's\nport. A second clone of the repo on this machine needs its own: PORT=<n> pm service install.\n\nState and logs, in <main checkout>/.pm/run/ (never committed): service.log (pm service logs), push.json\n(each push step's last outcome), push.log (a line per step per run), push.lock (one push at a time),\nsearch.json (the search index's measures since the start).\n\nHealth (pm service status, pm where): the supervisor holds the unit, and the site answers on its port\nwith X-PM-Store naming this clone's store and X-PM-Version naming this pm's build. Status also\nflags a push step that failed or has not succeeded for 1800 s, and prints the search index's\nmeasures inside the service beside the stage 4 trigger of pm's Search index design page: a search's p50\nover the last 100 searches (limit 50 ms), the first search after the start (limit 1 s), and the index's\nheap (limit 300 MB), the service's live heap less its live heap before the index was built, an upper bound.\n\nStale build: every 1 s the service rereads the pin in .pm/config.toml; once it pins another version (a\npull after pm upgrade) the service exits and the supervisor starts the installed pm again, which runs the new\npin. A service that answers on another build than the running pm, the pinned one, is stale in pm where, pm\nservice status and pm doctor. Fix: pm init (it copies this pm into the bin dir when another is there, then\ninstalls the service); when the installed pm already is this build, pm service install or pm service restart.\nA unit that runs another program than the installed pm (Python pm's unit runs the pm uv tool's interpreter)\nis stale there too, and session start leaves it: pm service install rewrites it.\n\nAgents: pm prime carries pm where's service line and push state, and pm show warns when a push needs\nattention, and while the search index crosses its stage 4 trigger. When the service is down, run pm\nservice restart; if that fails, raise an action for the owner (pm action need) and add a bug task (pm\ntask add). pm init installs the service; pm service stop stops it and keeps it stopped, at login and at\nsession start, until pm service restart or pm init; pm uninstall stops it and removes its unit.",
			Raw:         true,
			SubDest:     "sub",
			Subs: []*command{
				{
					Name:        "install",
					Help:        "install and start this clone's service (launchd on macOS, systemd on Linux), or update it; a no-op once installed and current",
					Description: "Install the pm service under the machine's supervisor, which starts it at login and restarts it after a crash: a launchd agent with KeepAlive on macOS, a systemd user service on Linux; refused on a machine with neither. The unit runs the installed pm (refused unless it is this pm's build: run pm init) with the current PATH (git must be on it) and serves on $PORT, else the port it was installed with, else the port in .pm/config.toml; give a second clone of the repo its own port once with PORT=<n> pm service install. Installing again rewrites a changed unit and restarts a service on another build. It waits 15 s for the site to answer for this store and fails when it does not (another clone's service on the port, say). pm init runs it.",
				},
				{
					Name:        "status",
					Help:        "whether the service is up and its site answers for this store, and its pushes; non-zero when either needs attention",
					Description: "Print the service's health line (as pm where does), each push step's last outcome, every push problem, the search index's measures and the log's path. Up means the supervisor holds the unit and the site answers on its port with X-PM-Store naming this store and X-PM-Version naming this pm's build; a push problem is a step whose last run failed or that has not succeeded for 1800 s. Exits non-zero when the service is down, stale or a push needs attention; each line names the command that fixes it.",
				},
				{
					Name:        "restart",
					Help:        "restart the service and wait for its site to answer; when it fails, raise an action for the owner and add a bug task",
					Description: "Restart the installed service, or load it when the supervisor does not hold it (enabling it first when pm service stop stopped it), then wait 15 s for the site to answer for this store. The fix when pm where shows the service down. Refused when it is not installed (run pm service install); when it fails, read pm service logs, raise an action for the owner (pm action need) and add a bug task (pm task add).",
				},
				{
					Name:        "stop",
					Help:        "stop this clone's service and keep it stopped, at login and at session start, until pm service restart or pm init",
					Description: "Disable the service at its supervisor and stop it (systemd: systemctl --user disable --now; launchd: launchctl disable, then bootout), then wait 15 s until neither the work store's socket nor the site answers, and say so; fails naming what still answers (a pm service run started by hand). The supervisor's disabled state is the record of the stop: the supervisor starts it neither at login nor after a crash, session start (pm init --session-start) leaves it stopped and its state names pm service restart, and pm where, pm service status and pm doctor show it stopped. Meanwhile every pm command that reads or writes work items refuses; pm uninstall still checks for unsynced work, through a pm service run of its own. A typed pm init or pm service restart enables and starts it again. Refused when it is not installed.",
				},
				{
					Name:        "logs",
					Help:        "print the end of the service's log, <main checkout>/.pm/run/service.log",
					Description: "Print the end of <main checkout>/.pm/run/service.log, where the service writes stdout and stderr: a line per request, refresh and reply write with its timings, and any error that stopped it. The push's own log is .pm/run/push.log beside it.",
					Args: []arg{
						{Flags: []string{"-n", "--lines"}, Dest: "lines", Kind: value, IsInt: true, Def: "50", Help: "how many lines (default 50)"},
					},
				},
				{
					Name:        "run",
					Hidden:      true,
					Help:        "the service's process, run by its supervisor: serve the site on $PORT at the config's listen address (127.0.0.1 when unset) and push every 10 minutes",
					Description: "Serve the site on $PORT (default: port in .pm/config.toml) at listen in .pm/config.toml (127.0.0.1 when unset; beside another specific address 127.0.0.1 too), letting in each request as access says (pm init --help); refused when listen is not loopback or site_url is set and access is not: a page is at most 10 s behind the records and the work store and states its data's age; an open page never reloads itself but shows within ~10 s that newer data exists, loaded on reload. Every 10 minutes, the first 10 after start, run pm push. Exits once .pm/config.toml pins another pm version, so the supervisor starts the installed pm again, which runs the new pin. The supervisor runs it; run it by hand only to debug, or on another PORT.",
				},
			},
		},
		{
			Name: "doctor",
			Help: "compare every managed piece with what this pm writes, and the clone and worktree with what pm init makes; report each difference, exit 1 on any (in a checkout whose pin is not the version the clone's pm service runs, the work store cannot be checked: its line names the mismatch and the fix); fail when the CLI that summary_runtime in .pm/config.toml names (claude or codex) is not on PATH, since the pm service summarizes with it, and never for the other runtime, whose sessions, and so whose owner-request judge, run only where it is installed; on Linux, where Codex is installed, fail when its sandbox cannot start (codex sandbox -- true: bwrap cannot make its namespaces, as under Ubuntu 24.04's AppArmor), naming the cause and the fix, which pm doctor leaves to the user; and name a pm release newer than the pin, with its notes (or say the release list cannot be read), and the launcher's pins that no checkout on this machine pins, which pm upgrade prunes: both leave the exit code alone",
		},
		{
			Name: "upgrade",
			Help: "first print the upgrade guide of each release the move crosses, after the pin up to this pm, oldest first, from the release notes this pm was built with (no network; it fails, writing nothing, when a crossed release's guide is missing); then move the pin in .pm/config.toml to this pm and rewrite every managed piece as it writes them (the fix pm doctor names for a changed one), removing the pre-package harness's and the ones an earlier pm wrote and this one retired (the records/ copy and guard workflows, the pre-commit section); writes files and prints the commit to make, never commits; then lists the clone's other worktrees whose checked-out branch pins another pm, where pm refuses every work-store command once the main checkout pins this one, each with 'merge or rebase it onto the pin move'; last, prune the launcher's pins (<data dir>/pm/pins/<X>/pm) that no checkout on this machine pins (each worktree of this clone and of every clone with a pm service unit), keeping each pin's sha256 so a later download is checked against it, and pruning none when any of those cannot be read",
			Args: []arg{
				{Flags: []string{"--to"}, Dest: "to", Metavar: []string{"X"}, Kind: value, Help: "the version to move to: the running pm's (the default), or another, which the installed pm launches to make the move; without it pm upgrade refuses a pin newer than the running pm (--to the pin rewrites the pieces at it)"},
			},
		},
		{
			Name: "uninstall",
			Help: "remove pm's pieces from this worktree (hook entries, .gitignore block, .pm/, an earlier pm's workflows and git hook sections in .pm/hooks) and the clone's and machine's setup (the store checkout, records/ links, records workspaces and their drafts/ branches and an earlier pm's sparse checkouts in every worktree, refused while a workspace has uncommitted edits; the pm service, this clone's Codex writable_roots, pm's lines in .git/info/exclude, a core.hooksPath an earlier pm pointed at .pm/hooks, the work store (refused while it holds what the remote lacks; with the pm service stopped, it runs pm service run for that check)); keeps the records branch and the remote's work store (refs/pm/work); never commits",
		},
		{
			Name:        "init",
			Help:        "install pm: the repo's files on first install (--site-url sets the public site link, --listen and --access who reaches it), then this clone, this worktree and the pm service (PORT=<n> sets its port, and on a first install the config's; PORT=<n> pm service install moves only the service's); session start runs it; never commits on the code branch",
			Description: "Install pm, doing only what is missing. Repo, on first install only (no .pm/config.toml yet): write .pm/ (config.toml, README.md, .gitignore), pm's hook entries in .claude/settings.json and .codex/hooks.json, the Codex rule .codex/rules/pm.rules (pm runs outside Codex's sandbox), Codex's auto mode in .codex/config.toml (approval_policy on-request, approvals_reviewer auto_review, sandbox_mode workspace-write; Codex reads it in a repo you trust; a key you set to another value stays yours: pm doctor does not name it, pm upgrade keeps it, pm uninstall leaves it) and pm's .gitignore lines; create the records branch with an empty store and push it when the remote has none; print the commit to make. After that pm init leaves the repo's files alone: pm doctor reports a changed or missing piece and pm upgrade rewrites it. Clone and worktree, every run: copy this pm into the bin dir when another is there, take out Beads' hook entries and CLAUDE.md block, unset a core.hooksPath that names .pm/hooks, where an earlier pm kept its git hooks, while nothing but pm's sections is there (pm installs none; a hooks path elsewhere, or one holding hooks of yours, stays), list .pm/store/ and .pm/run/ in .git/info/exclude, check out the records store at <main checkout>/.pm/store/records if missing, give this worktree its records/ (in the main checkout the link to the store, with the store in its .claude/settings.local.json; in any other worktree its records workspace, a worktree of branch drafts/<worktree's name> at <worktree>/records in place of an earlier pm's link, where its sessions edit records) and turn off the sparse checkout an earlier pm set once HEAD and the index track no records/, add the clone's .git and the stores to the writable roots of $CODEX_HOME/config.toml, then install the pm service (pm service install) and have it attach the work store, which only the service opens (cloned from the remote's refs/pm/work, or created and pushed). Session start runs it in every worktree, and starts an installed service that does not answer; once all is set up it prints 'already set up'. Site port: a new repo's config gets $PORT, else the first free port from 8000 up that no pm service unit on this machine names; a clone's service serves on $PORT, else its unit's port, else the config's. Refuses, writing nothing, when another server holds that port, and names a free one: PORT=<n> pm init. .pm/config.toml, tracked: version (the pm every session must run; pm upgrade moves it), remote and main_branch (origin and its default branch), port (the site port), site_url (--site-url), listen (--listen) and access (--access). The site is three settings: listen is the address it binds, 127.0.0.1 (this machine only) when unset; site_url is the link pm prints and the one Host besides this machine's it serves; access is how a request from beyond this machine gets in, required once listen is not loopback or site_url is set (the service does not start without it). A request is local, and served, only when its TCP peer is loopback, its Host is localhost or 127.0.0.1 and Cloudflare's edge did not forward it (Cf-Connecting-IP); any other must name site_url's host, or come through Cloudflare's edge. access = \"cloudflare\": with access_team (the Cloudflare Access team domain, <team>.cloudflareaccess.com) and access_aud (the Access application's AUD tag), set by hand, such a request is served only when its Cf-Access-Jwt-Assertion verifies against them (RS256 by the team's keys, aud, iss, unexpired), and every one is refused while either is missing. access = \"none\": the network is the gate; such a request reads the site but may not reply (its pages show no reply form, and a POST /reply is refused), since pm cannot tell the owner from anyone else on it; a request Cloudflare's edge forwarded is refused. A config with access_team and no access gets access = \"cloudflare\" from pm init. pm doctor names a missing key, and the service reads them when it starts.",
			Groups:      []bool{false},
			Args: []arg{
				{Flags: []string{"--session-start"}, Dest: "session_start", Kind: switchOn, Help: "what session start runs, without $PORT: install the pm service when it is missing and start an installed one that does not answer, so a session in a clone brings its service up; one pm service stop stopped is left stopped and reported (pm service restart starts it); a running one, a stale one included, is left as it is and reported (pm service restart restarts it)"},
				{Flags: []string{"--site-url"}, Dest: "site_url", Metavar: []string{"URL"}, Kind: value, Help: "the site's public base URL (a tunnel to the pm service), written to site_url in .pm/config.toml for you to commit: every link pm prints (pm record link, pm show, pm where) uses it instead of http://localhost:<port>, and the site serves its host besides localhost, behind access; '' clears it"},
				{Flags: []string{"--listen"}, Dest: "listen", Metavar: []string{"ADDR"}, Kind: value, Help: "the IP address the site binds, written to listen in .pm/config.toml for you to commit: 0.0.0.0 serves every interface, a LAN address one (the service binds 127.0.0.1 beside it); a non-loopback one needs access; '' clears it (127.0.0.1); pm service restart applies it"},
				{Flags: []string{"--access"}, Dest: "access", Choices: []string{"cloudflare", "none"}, Kind: value, Help: "how a request from beyond this machine gets in, written to access in .pm/config.toml for you to commit: cloudflare verifies a Cloudflare Access token (access_team, access_aud), none lets the network read and replies come only from this machine; required with a non-loopback listen or a site_url"},
				{Flags: []string{"--import-bd"}, Dest: "import_bd", Metavar: []string{"FILE"}, Kind: value, Group: 1, Help: "only import the bd export in FILE into this clone's work store, through the pm service, as one commit; refuses a store that holds any item, and an export it cannot map; nothing else runs"},
				{Flags: []string{"--import"}, Dest: "import", Metavar: []string{"FILE"}, Kind: value, Group: 1, Help: "only import the pm export in FILE (what pm export printed in another clone) into this clone's work store, ids kept, as --import-bd does"},
			},
		},
		{
			Name:        "push",
			Hidden:      true,
			Help:        "sync the work store, summarize today and push the records branch; what the pm service runs every 10 minutes, not a session command",
			Description: "Sync the work store with the remote, then summarize today (pm day summarize only when today's activity changed), then push the records branch when the store is ahead of <remote>/records: fetch, rebase onto it if it moved (under the store lock; a rebase that stops is aborted, leaving the store as it was), push. Each step has a 120s timeout; a second run while one holds the lock exits at once. Each step's outcome goes to <clone>/.pm/run/push.json (read by pm show, pm where, pm service status and the site) and <clone>/.pm/run/push.log, a line per step.",
		},
		{
			Name: "where",
			Help: "list every location with its state: the store, this checkout and its records/ (the main checkout's link to the store, or a worktree's records workspace: its branch, uncommitted files, conflict markers and how far it is behind the records branch), the work store (in a checkout whose pin is not the version the clone's pm service runs, the mismatch and the fix: merge or rebase onto main's pin move, or pm service restart), the Codex sandbox roots, the pm service, the last push, and the site; 'pm where records' prints only the store's path",
			Args: []arg{
				{Dest: "what", Arity: optional, Choices: []string{"records"}, Kind: value, Help: "print only this location's path"},
			},
		},
		{
			Name:        "clean",
			Help:        "list each worktree with keep or remove and the reason; --apply removes the agent worktrees (.claude/worktrees/) that no live session owns and whose work is saved, and the interactive-mode files of sessions idle for a day",
			Description: "List every worktree of this clone with keep or remove and the reason; a dry run unless --apply. Only an agent worktree, under <main checkout>/.claude/worktrees/, is ever removed; never the main checkout, the records store (.pm/store/records), a records workspace on its own or the worktree pm clean runs in. Owned, so kept: a worktree Claude Code locked for a live process (`claude <kind> <name> (pid N start T)` in .git/worktrees/<name>/locked; the lock is stale when pid N is gone or, on Linux, started at another time than T; on macOS a live pid owns it), a worktree someone else locked, and one a live session used: an entry of a Claude Code transcript (<config dir>/projects/) or a Codex rollout ($CODEX_HOME/sessions/) written in the last 30 minutes whose directory is in the worktree or whose tool call names the worktree's path (a subagent runs in its parent's directory). Removed, when clean (no change, no untracked file; its ignored files go with it, as git worktree remove deletes them) and holding no other worktree but its records workspace (<worktree>/records, which goes first with its drafts/ branch, and keeps the worktree while it has uncommitted edits or a draft commit): one whose commits are on <remote>/<main branch> (its branch deleted too), one whose branch a PR merged into <main branch> took at its tip (a squash merge, asked of gh; kept when gh is missing or fails; its branch deleted too), and one whose branch has nothing beyond where it was pushed: its upstream, unless that is the main branch, else <remote>/<branch> (its branch kept, as it is not merged). Everything else is kept: uncommitted changes, commits never pushed. The branches compare with <remote>/<main branch> as last fetched: run git fetch first. --apply takes a stale lock off, runs git worktree remove (never --force, so git refuses a worktree that changed meanwhile; for a worktree whose directory is gone it drops git's entry), and deletes a merged branch at the tip it judged. It refuses, removing nothing, when a recent transcript cannot be read. After the worktrees it lists each session's interactive-mode file (<main checkout>/.pm/run/sessions/<session id>, which pm interactive writes): removed once its session has been idle for a day (no transcript or rollout written in the last 24 hours), as a session that crashed leaves it; a session that ends removes its own (pm hook session-end). Exits 1 when a removal failed, naming why on its line.",
			Args: []arg{
				{Flags: []string{"--apply"}, Dest: "apply", Kind: switchOn, Help: "remove the worktrees the dry run lists as remove; without it pm clean changes nothing"},
			},
		},
		{
			Name:        "interactive",
			Help:        "turn the owner-request Stop check off for this session, so asks in chat pass, until pm autopilot, and print the interactive request rule; run it only when the owner asks",
			Description: "Turn the owner-request Stop check (pm hook owner-request) off for this session alone: its stops pass without the judge, so asking the owner in chat is fine, until pm autopilot. It writes <main checkout>/.pm/run/sessions/<session id>, the session from the environment (CLAUDE_CODE_SESSION_ID, or Codex's session), and refuses when none is set; then it prints the request rule of interactive mode, which the SessionStart hook pm prime --request-rule also gives the session from then on, after a compaction too. The session's end removes the mode (pm hook session-end), so a session resumed after it ended, a claude -p or codex exec run resumed included, starts in autopilot. Run it only when the owner asks for interactive mode; nothing enforces that, so the rule is the agent's to keep. The uncommitted-records check (pm hook stop) stays on. The mode is local to the clone, shared by its worktrees and never synced; pm clean removes one a crashed session left, once it has been idle for a day.",
		},
		{
			Name:        "autopilot",
			Hidden:      true,
			Help:        "turn the owner-request Stop check back on for this session, the default, and print the autopilot request rule; a no-op in autopilot",
			Description: "Turn the owner-request Stop check back on for this session: it removes <main checkout>/.pm/run/sessions/<session id>, which pm interactive wrote, the session from the environment, and refuses when none is set; then it prints the request rule of autopilot. Autopilot is every session's default; in a session already in it, nothing changes and the first line says so. Run it when the owner asks.",
		},
		{
			Name:        "export",
			Hidden:      true,
			Help:        "print every item of the work store, one JSON object per line, ordered by id; pm init --import reads it in another clone",
			Description: "Print every item of this clone's work store, one JSON object per line, ordered by id. pm init --import FILE in another clone reads it, to move a project's items into a new repo's store.",
			Args: []arg{
				{Flags: []string{"--store"}, Dest: "store", Metavar: []string{"DIR"}, Kind: value, Help: "the work store at DIR (<main checkout>/.pm/store/work), read through the pm service of the clone DIR belongs to, without the repo's config"},
			},
		},
		{
			Name: "version",
			Help: "print this pm's version, dev for an untagged build; outside any repo too",
		},
		{
			Name:   "prime",
			Hidden: true,
			Help:   fmt.Sprintf("pm's rules, then the rule for asking the owner in this session's mode, then pm init, pm where and pm show: the context a session starts with; the SessionStart hooks run --rules 1 to --rules %d, --request-rule and --state, and an agent may run it by hand", len(hooks.Starts)),
			Groups: []bool{false},
			Args: []arg{
				{Flags: []string{"--rules"}, Dest: "part", Metavar: []string{"N"}, Choices: chunkNumbers(), Kind: value, IsInt: true, Group: 1, Help: "only chunk N of the rules and the command list, under a title naming its sections: one hook each on SessionStart and SubagentStart, since Claude Code passes a hook's text inline only up to 10,000 characters"},
				{Flags: []string{"--state"}, Dest: "part", Kind: switchTo, Constant: "state", Group: 1, Help: "only pm init, pm where and pm show, cut at a line to 10,000 characters: the last SessionStart hook; in a Codex session it opens with a line naming the pm hooks Codex skips, untrusted or changed since trusted (codex app-server, asked again only when .codex/hooks.json or your Codex trust changed)"},
				{Flags: []string{"--request-rule"}, Dest: "part", Kind: switchTo, Constant: "request-rule", Group: 1, Help: "only the rule for asking the owner in the session's mode (autopilot, or interactive: pm interactive --help), under a heading naming it, read from the hook input's session_id (run by hand, this session's), autopilot's when the mode cannot be read: its own SessionStart hook, beside the rules chunks, never on SubagentStart"},
				{Flags: []string{"--subagent"}, Dest: "part", Kind: switchTo, Constant: "subagent", Group: 1, Help: "only pm's git rule for agents, one line: the last SubagentStart hook, beside the rules chunks"},
				{Flags: []string{"--hook-json"}, Dest: "hook_json", Kind: switchOn, Help: "read the SessionStart or SubagentStart input on stdin and print the hook's JSON envelope, as Claude Code, Codex and Antigravity read it"},
			},
		},
		{
			Name:    "hook",
			Hidden:  true,
			Help:    "what a runtime hook runs: the hook input JSON on stdin; installs nothing",
			SubDest: "sub",
			Subs: []*command{
				{
					Name: "stop",
					Help: "Stop: block once while records are uncommitted: in a worktree, any in its own records workspace (each named, conflict markers too); in the main checkout, those in the store that this session's tool calls name, leaving out a record that only a still-running subagent's prompt names",
				},
				{
					Name:        "owner-request",
					Help:        "Stop: block once while the reply asks the owner for something no open need or action of this session covers",
					Description: "Stop: block once while the reply asks the owner for something no open need or action of this session covers. In a session in interactive mode (pm interactive --help) it lets every stop through without the judge. A small model on the session's own runtime judges the reply: Claude Haiku through claude -p for Claude Code, gpt-5.6-luna through codex exec for Codex, gemini-3.8-flash-low through agy -p for Antigravity, each run from an empty temp directory with no hooks, no project instructions and no saved session. Each runtime's hook entry names its runtime; pm never guesses it. When the check cannot run (the runtime's CLI is missing, fails or times out), it exits 1 with the cause on stderr: Claude Code shows it, Codex and Antigravity let the stop through.",
					Args: []arg{
						{Flags: []string{"--runtime"}, Dest: "runtime", Choices: ask.Runtimes, Kind: value, Help: "the session's runtime, which the judge runs on; pm init writes claude in .claude/settings.json, codex in .codex/hooks.json and antigravity in .agents/hooks.json (default: claude, as an entry written before this flag)"},
					},
				},
				{
					Name:        "ask",
					Help:        "PermissionRequest and PostToolUse of AskUserQuestion (Claude Code), PostToolUse of request_user_input_async and UserPromptSubmit (Codex): raise the session's ask-tool question as a question need the owner can answer on the site too, and close it with the first answer",
					Description: "Raise the session's ask-tool question as a question need under the newest open task the session holds (else none), so the owner can answer it on the site as well as in the session; the first answer to close the need wins, and no transcript or rollout is read. Claude Code runs it on PermissionRequest of AskUserQuestion, beside the question's dialog, for up to a day: it raises the question and waits on one call to the pm service; on a site reply it closes the need as answered on the site and answers the tool with the reply, one \"<question>: <answer>\" line per question (an answer naming an option's label is that option; a reply with no such line answers every question whole); on a close elsewhere it exits; when Claude Code stops it (SIGTERM, on Esc or the session ending) it closes the need as dismissed. Claude Code runs it on PostToolUse of AskUserQuestion too: it closes the call's open question with the dialog's answers. A subagent's call steps aside. Codex runs it on PostToolUse of request_user_input_async, which returns at once: it raises the question once, by its call id (tool_use_id), and steps aside for any other tool; and on UserPromptSubmit: it closes the session's open questions with the prompt the owner typed, leaving out a message the pm service relayed. The pm service closes a Codex question as answered on the site before it queues the site's answer into the session. It fails open: on its own error it says why on stderr, prints nothing and exits 0.",
					Args: []arg{
						{Flags: []string{"--runtime"}, Dest: "runtime", Choices: ask.Runtimes, Required: true, Kind: value, Help: "the session's runtime; pm init writes claude in .claude/settings.json and codex in .codex/hooks.json"},
					},
				},
				{
					Name: "session-end",
					Help: "SessionEnd: remove the ended session's interactive-mode file (pm interactive --help)",
				},
			},
		},
		{
			Name:        "commit",
			Help:        "commit your hand edits to records, named by path, on the records branch",
			Description: "Commit only the named records, so other sessions' uncommitted edits are left alone. With no path, it lists what is uncommitted and commits nothing. In a worktree, records/ is the worktree's own records workspace (branch drafts/<worktree>, made by pm init): pm commit first brings it onto the records branch (follow: the records branch's changes since its base merged into your uncommitted edits with git merge-file, conflict markers where both changed the same lines), refuses a named file with conflict markers, naming the records commits that changed it under your edit, and refuses a file the shared store has uncommitted edits to; then it commits the named files on the records branch in one commit, so other sessions see them. A design page goes into the workspace's draft commit instead, tagged with its sprint: the open sprint whose Design pages link the page and in which this session holds a task (--sprint names one of several; none is refused: link the page first). It is published when that sprint closes (pm sprint close), once its code is on main; until then the site shows it as this worktree's version of the page. A page committed back to its published text leaves the draft. A page's draft in a workspace belongs to one sprint: a page drafted there for another open sprint is refused. A follow that leaves a drafted page with conflict markers keeps its sprint, and that sprint's close refuses until it is resolved and committed again (or discarded). Every other pm write from a worktree commits on the records branch, then follows the workspace. In the main checkout, records/ is the shared store and a design page is refused: edit design pages in a worktree. A record uses only these fenced blocks: ::: decision, ::: result and ```mermaid; put a one-line reading under each diagram or large table. An image file (.svg, .png, .jpg, .webp) beside a record is named and committed like one; the site serves it next to the record's page.",
			Args: []arg{
				{Flags: []string{"-m", "--message"}, Dest: "message", Required: true, Kind: value, Help: "what the hand edit changed"},
				{Flags: []string{"--sprint"}, Dest: "sprint", Metavar: []string{"ID"}, Kind: value, Help: "the sprint a named design page's draft belongs to, when several open sprints in which this session holds a task link it"},
				{Dest: "paths", Metavar: []string{"PATH"}, Arity: many, Kind: value, Help: "a record you edited: records/<…>.md, a path in the workspace (in the main checkout, the store), relative to it from inside it, or relative to it from anywhere (sprints/<…>.md)"},
			},
		},
	},
}
