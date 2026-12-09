package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/Yeeef/pm/internal/config"
	"github.com/Yeeef/pm/internal/session"
	"github.com/Yeeef/pm/internal/work"
	"slices"
)

// The work-store commands: task ready, edit and release, dep add and rm, comment add, reply add and sync,
// leaves of the command tree in commands.go, and two forms of tree commands, pm show ID and pm task add --task TASK.
// Each parses its own arguments with pflag and prints its own help, connects to the pm service that holds the store
// once, and disconnects at exit.

// storeCommand is one of them.
type storeCommand struct {
	// usage is the synopsis after "pm ": the command's words, then its flags with their metavars, an optional one in
	// [ ], alternatives as (A | B) when one is required and [A | B] when neither is. The help renderer takes the
	// metavars, required flags and groups from it (storeHelpCommand); the usage line it prints is the renderer's.
	usage string
	about string
	flags func(fs *pflag.FlagSet)
	id    string // the help of its one positional argument, ID; "" for none
	run   func(c *storeCall) error
}

// storeCall is one run of a store command: its parsed flags and arguments, the store, who runs it, and its output.
type storeCall struct {
	fs      *pflag.FlagSet
	args    []string
	d       *work.Dolt
	session string                    // this command's agent session; "" for the owner at a shell
	live    func(session string) bool // whether a session is live
	stdin   io.Reader
	stdout  io.Writer
}

// storeForms are the two forms of tree commands that are work-store commands: pm show with an item id, and pm task
// add with --task. Their tree command's help names them.
var storeForms = map[string]*storeCommand{
	"show ID": {
		usage: "show ID [--json]",
		about: "One item, any type: its fields, holder and whether that session is live, blockers, children, needs " +
			"and comments. Without ID, pm show prints project state level by level (pm show --help).",
		flags: func(fs *pflag.FlagSet) { fs.Bool("json", false, "the item as one JSON object, as pm export prints it") },
		id:    "the item's id, any type",
		run:   showItem,
	},
	"task add --task": {
		usage: "task add --task TASK --title TITLE [--text TEXT | --text-file FILE]",
		about: "Add a sub-task under the open task TASK; a sprint's task is pm task add --sprint ID. Its description " +
			"is the body: --text, or --text-file - <<'EOF' … EOF.",
		flags: func(fs *pflag.FlagSet) {
			fs.String("task", "", "the open task it is a part of (required)")
			fs.String("title", "", "the sub-task's title (required)")
			textFlags(fs, "the description")
		},
		run: subTaskAdd,
	},
}

// storeCommands is every work-store command by name: the tree's leaves that are one, by path, and the forms.
var storeCommands = func() map[string]*storeCommand {
	out := map[string]*storeCommand{}
	for name, sc := range storeForms {
		out[name] = sc
	}
	var walk func(c *command)
	walk = func(c *command) {
		if c.Store != nil {
			out[c.Path()] = c.Store
		}
		for _, s := range c.Subs {
			s.Parent = c
			walk(s)
		}
	}
	walk(tree)
	return out
}()

func onFlag(fs *pflag.FlagSet) { fs.String("on", "", "the blocker (required)") }

func textFlags(fs *pflag.FlagSet, what string) {
	fs.String("text", "", what+", as one argument")
	fs.String("text-file", "", what+", from a file; - reads stdin, from a pipe or heredoc only")
}

// storeFormOf is the form argv names, if any, and its arguments after the name: pm show with an id first, and pm task
// add with --task. Any other pm show or pm task add is the command tree's.
func storeFormOf(argv []string) (string, []string, bool) {
	if len(argv) >= 2 && argv[0] == "show" && !strings.HasPrefix(argv[1], "-") {
		return "show ID", argv[1:], true
	}
	if len(argv) >= 2 && argv[0] == "task" && argv[1] == "add" {
		for _, a := range argv[2:] {
			if a == "--task" || strings.HasPrefix(a, "--task=") {
				return "task add --task", argv[2:], true
			}
		}
	}
	return "", nil, false
}

// runStoreCommand parses args for the named command and runs it on the store open opens, closing it after.
func runStoreCommand(name string, args []string, open func() (*work.Dolt, error), stdin io.Reader,
	stdout io.Writer) error {
	sc := storeCommands[name]
	fs := pflag.NewFlagSet("pm "+name, pflag.ContinueOnError)
	fs.SortFlags = false
	fs.SetOutput(io.Discard)
	if sc.flags != nil {
		sc.flags(fs)
	}
	hc := storeHelpCommand(sc, fs)
	usage := "usage: " + hc.Usage()
	if err := fs.Parse(args); errors.Is(err, pflag.ErrHelp) {
		fmt.Fprint(stdout, hc.HelpText())
		return nil
	} else if err != nil {
		return fmt.Errorf("%v\n%s", err, usage)
	}
	want := 0
	if sc.id != "" {
		want = 1
	}
	if fs.NArg() != want {
		return fmt.Errorf("pm %s takes %d argument(s), not %d\n%s", name, want, fs.NArg(), usage)
	}
	d, err := open()
	if err != nil {
		return err
	}
	c := &storeCall{fs: fs, args: fs.Args(), d: d, session: currentSession(), live: session.Live, stdin: stdin,
		stdout: stdout}
	return errors.Join(sc.run(c), d.Shutdown())
}

var (
	usageMetavar = regexp.MustCompile(`--([a-z-]+) ([A-Z_]+)`)
	usageGroup   = regexp.MustCompile(`[(\[]([^()\[\]]*\|[^()\[\]]*)[)\]]`)
)

// storeHelpCommand is a store command as a tree command, for the help renderer every other command's --help uses:
// its positional ID, and each flag as fs defines it, with the metavar, requiredness and group its usage declares.
func storeHelpCommand(sc *storeCommand, fs *pflag.FlagSet) *command {
	c := &command{Name: "pm", Description: sc.about}
	for _, w := range strings.Fields(sc.usage) {
		if w == "ID" || strings.HasPrefix(w, "-") || strings.HasPrefix(w, "[") || strings.HasPrefix(w, "(") {
			break
		}
		c = &command{Name: w, Parent: c, Description: sc.about}
	}
	meta := map[string]string{}
	for _, m := range usageMetavar.FindAllStringSubmatch(sc.usage, -1) {
		meta[m[1]] = m[2]
	}
	group := map[string]int{}
	for _, m := range usageGroup.FindAllStringSubmatchIndex(sc.usage, -1) {
		c.Groups = append(c.Groups, sc.usage[m[0]] == '(')
		for _, f := range usageMetavar.FindAllStringSubmatch(sc.usage[m[2]:m[3]], -1) {
			group[f[1]] = len(c.Groups)
		}
	}
	optional := regexp.MustCompile(`\[[^\]]*\]`).ReplaceAllString(sc.usage, "")
	fs.VisitAll(func(f *pflag.Flag) {
		a := arg{Flags: []string{"--" + f.Name}, Dest: f.Name, Kind: value, Group: group[f.Name],
			Help: strings.TrimSuffix(f.Usage, " (required)")}
		if f.Value.Type() == "bool" {
			a.Kind = switchOn
		} else {
			if meta[f.Name] == "" {
				panic(fmt.Sprintf("pm: the usage of pm %s gives --%s no metavar", sc.usage, f.Name))
			}
			a.Metavar = []string{meta[f.Name]}
		}
		a.Required = a.Group == 0 && strings.Contains(optional, "--"+f.Name+" ")
		c.Args = append(c.Args, a)
	})
	if sc.id != "" {
		c.Args = append(c.Args, arg{Dest: "id", Metavar: []string{"ID"}, Kind: value, Required: true, Help: sc.id})
	}
	return c
}

func (c *storeCall) flag(name string) string {
	v, _ := c.fs.GetString(name)
	return v
}

// text is the body from --text or --text-file, and whether one was given; both, or an empty body, are refused.
func (c *storeCall) text() (string, bool, error) {
	t, f := c.fs.Changed("text"), c.fs.Changed("text-file")
	switch {
	case t && f:
		return "", false, errors.New("give the body with --text or --text-file, not both")
	case t:
		v := strings.TrimSpace(c.flag("text"))
		if v == "" {
			return "", false, errors.New("--text is empty")
		}
		return v, true, nil
	case f:
		v, err := readTextFile(c.flag("text-file"), c.stdin)
		if err == nil && v == "" {
			err = fmt.Errorf("--text-file %s is empty", c.flag("text-file"))
		}
		return v, err == nil, err
	}
	return "", false, nil
}

// readTextFile is the body --text-file names. - reads stdin, but only a pipe or a file (a heredoc is one): an agent's
// shell may hold stdin open as a socket or tty that never ends, so anything else is refused without reading.
func readTextFile(path string, stdin io.Reader) (string, error) {
	if path != "-" {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("--text-file %s: no such file", path)
		}
		if err != nil {
			return "", fmt.Errorf("--text-file %s: %w", path, err)
		}
		return config.PyStrip(string(b)), nil
	}
	if f, ok := stdin.(*os.File); ok {
		st, err := f.Stat()
		if err != nil || st.Mode()&(os.ModeNamedPipe) == 0 && !st.Mode().IsRegular() {
			return "", errors.New("--text-file - reads stdin, which here is not a pipe or a file; pass the body " +
				"with a quoted heredoc: pm … --text-file - <<'EOF' … EOF")
		}
	}
	b, err := io.ReadAll(stdin)
	if err != nil {
		return "", fmt.Errorf("--text-file -: %w", err)
	}
	return config.PyStrip(string(b)), nil
}

// item is the item with this id, refused when it is missing or not of type want.
func (c *storeCall) item(id string, want work.Type) (work.Item, error) {
	items, err := c.d.Get(id)
	if err != nil {
		return work.Item{}, err
	}
	if items[0].Type != want {
		return work.Item{}, fmt.Errorf("%s is a %s, not a %s", id, items[0].Type, want)
	}
	return items[0], nil
}

func taskReady(c *storeCall) error {
	items, err := c.d.Items()
	if err != nil {
		return err
	}
	x, err := work.NewIndex(items)
	if err != nil {
		return err
	}
	sprint := c.flag("sprint")
	if sprint != "" {
		if s := x.Item(sprint); s == nil || s.Type != work.Sprint {
			return fmt.Errorf("--sprint %s names no sprint", sprint)
		}
	}
	ready := []work.Item{}
	for _, it := range x.ReadyTasks(c.live) {
		if sprint == "" || slices.Contains(x.Ancestors(it.ID), sprint) {
			ready = append(ready, it)
		}
	}
	if json, _ := c.fs.GetBool("json"); json {
		return writeJSON(c.stdout, ready)
	}
	if len(ready) == 0 {
		fmt.Fprintln(c.stdout, "no ready tasks")
		return nil
	}
	for _, it := range ready {
		line := it.ID + "  " + it.Title
		if it.Holder != nil {
			line += fmt.Sprintf("  (stale holder %s, claimed %s)", short(it.Holder.Session),
				it.Holder.ClaimedAt.Format(time.RFC3339))
		}
		fmt.Fprintln(c.stdout, line)
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", b)
	return err
}

func short(session string) string {
	if len(session) > 8 {
		return session[:8]
	}
	return session
}

// showItem is pm show ID: the item, then its children, needs and comments.
func showItem(c *storeCall) error {
	items, err := c.d.Items()
	if err != nil {
		return err
	}
	x, err := work.NewIndex(items)
	if err != nil {
		return err
	}
	id := c.args[0]
	it := x.Item(id)
	if it == nil {
		return fmt.Errorf("no item %s in the work store", id)
	}
	if asJSON, _ := c.fs.GetBool("json"); asJSON {
		return writeJSON(c.stdout, it)
	}
	line := func(i *work.Item) string {
		state := string(i.Status)
		if i.Resolution != "" {
			state += " (" + string(i.Resolution) + ")"
		}
		return fmt.Sprintf("%s  %s  %s  %s", i.ID, i.Type, state, i.Title)
	}
	stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }
	out := []string{line(it)}
	if p := x.Item(it.Parent); p != nil {
		out = append(out, "parent: "+line(p))
	}
	if it.Holder != nil {
		liveness := "not live"
		if c.live(it.Holder.Session) {
			liveness = "live"
		}
		out = append(out, fmt.Sprintf("holder: session %s (%s), claimed %s", it.Holder.Session, liveness,
			stamp(it.Holder.ClaimedAt)))
	}
	for _, b := range it.BlockedBy {
		if bi := x.Item(b); bi != nil {
			out = append(out, "blocked by: "+line(bi))
		} else {
			out = append(out, "blocked by: "+b)
		}
	}
	if len(it.Labels) > 0 {
		out = append(out, "labels: "+strings.Join(it.Labels, ", "))
	}
	if n := it.Need; n != nil {
		need := "need: " + string(n.Kind)
		if n.RaisedBy != nil {
			need += ", raised by session " + n.RaisedBy.Session
		}
		if n.Review != nil && n.Review.PR != "" {
			need += ", PR " + n.Review.PR
		}
		out = append(out, need+fmt.Sprintf(", owner replies delivered: %d", n.Delivered))
	}
	dates := "created " + stamp(it.CreatedAt) + ", updated " + stamp(it.UpdatedAt)
	if !it.ClosedAt.IsZero() {
		dates += ", closed " + stamp(it.ClosedAt)
		if it.ClosedBy != "" {
			dates += " by " + it.ClosedBy
		}
	}
	out = append(out, dates)
	if it.CloseReason != "" {
		out = append(out, "close reason: "+it.CloseReason)
	}
	if d := strings.TrimSpace(it.Description); d != "" {
		out = append(out, "", d)
	}
	var children, needs []string
	for _, ch := range items {
		if ch.Parent != id {
			continue
		}
		if ch.Type == work.Need {
			needs = append(needs, "  "+line(&ch))
		} else {
			children = append(children, "  "+line(&ch))
		}
	}
	if len(children) > 0 {
		out = append(out, "", "children:")
		out = append(out, children...)
	}
	if len(needs) > 0 {
		out = append(out, "", "needs:")
		out = append(out, needs...)
	}
	if len(it.Comments) > 0 {
		out = append(out, "", "comments:")
		for _, cm := range it.Comments {
			out = append(out, fmt.Sprintf("  %s  %s (%s)", stamp(cm.CreatedAt), cm.Author, cm.Kind))
			for _, l := range strings.Split(strings.TrimSpace(cm.Text), "\n") {
				out = append(out, "    "+l)
			}
		}
	}
	_, err = fmt.Fprintln(c.stdout, strings.Join(out, "\n"))
	return err
}

// subTaskAdd is pm task add --task TASK: a sub-task under an open task.
func subTaskAdd(c *storeCall) error {
	parent, title := strings.TrimSpace(c.flag("task")), strings.TrimSpace(c.flag("title"))
	if parent == "" {
		return errors.New("--task TASK is empty")
	}
	if title == "" {
		return errors.New("--title is required")
	}
	body, _, err := c.text()
	if err != nil {
		return err
	}
	p, err := c.item(parent, work.Task)
	if err != nil {
		return err
	}
	if p.Status != work.Open {
		return fmt.Errorf("task %s is closed; a sub-task goes under an open task", parent)
	}
	made, err := c.d.Create(work.New{Type: work.Task, Parent: parent, Title: title, Description: body})
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "created task %s under task %s; claim it with pm task claim %s\n", made.ID, parent, made.ID)
	return nil
}

func taskEdit(c *storeCall) error {
	id := c.args[0]
	var title, desc *string
	if c.fs.Changed("title") {
		t := strings.TrimSpace(c.flag("title"))
		if t == "" {
			return errors.New("--title is empty")
		}
		title = &t
	}
	body, ok, err := c.text()
	if err != nil {
		return err
	}
	if ok {
		desc = &body
	}
	if title == nil && desc == nil {
		return errors.New("nothing to edit: give --title, a description (--text or --text-file), or both")
	}
	if _, err := c.item(id, work.Task); err != nil {
		return err
	}
	if err := c.d.Edit(id, title, desc); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "edited %s\n", id)
	return nil
}

func taskRelease(c *storeCall) error {
	id := c.args[0]
	if c.session == "" {
		return errors.New("no session to release for: $CLAUDE_CODE_SESSION_ID, $CODEX_THREAD_ID and $ANTIGRAVITY_CONVERSATION_ID are unset")
	}
	if _, err := c.item(id, work.Task); err != nil {
		return err
	}
	if err := c.d.Release(id, c.session); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "released %s\n", id)
	return nil
}

func dep(c *storeCall, add bool) error {
	id, on := c.args[0], strings.TrimSpace(c.flag("on"))
	if on == "" {
		return errors.New("--on BLOCKER is required")
	}
	if add {
		if err := c.d.DepAdd(id, on); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s now waits on %s\n", id, on)
		return nil
	}
	if err := c.d.DepRemove(id, on); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "%s no longer waits on %s\n", id, on)
	return nil
}

func commentAdd(c *storeCall) error {
	id := c.args[0]
	body, ok, err := c.text()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("no note: give --text or --text-file")
	}
	author := c.session
	if author == "" {
		author = "owner"
	}
	if _, err := c.d.Comment(id, work.Note, author, body); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "added a note to %s\n", id)
	return nil
}

// openNeed is the open need with this id, refused when it is not one.
func (c *storeCall) openNeed(id string) error {
	it, err := c.item(id, work.Need)
	if err != nil {
		return err
	}
	if it.Status != work.Open {
		return fmt.Errorf("%s is closed already (%s)", id, it.Resolution)
	}
	return nil
}

func replyAdd(c *storeCall) error {
	id := c.args[0]
	body, ok, err := c.text()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("no answer: give --text or --text-file")
	}
	if err := c.openNeed(id); err != nil {
		return err
	}
	if _, err := c.d.Comment(id, work.Reply, "owner", body); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "added the owner's reply to %s; it stays open until the session that raised it records "+
		"the answer\n", id)
	return nil
}

// syncNow is pm sync: the service syncs (CALL pm_sync()), and its lines are printed.
func syncNow(c *storeCall) error {
	lines, err := c.d.CallSync()
	if err != nil {
		return err
	}
	for _, l := range lines {
		fmt.Fprintln(c.stdout, l)
	}
	return nil
}

// ---------------------------------------------------------------- sessions

// currentSession is this command's agent session (agentSession): Claude Code's session id or Codex's root session id,
// or "". Execute refuses a command whose session is ambiguous before it runs; one that reaches here is a bug.
func currentSession() string {
	s, _, err := agentSession()
	if err != nil {
		panic(fmt.Sprintf("a command ran with an ambiguous session, which Execute refuses: %v", err))
	}
	return s
}

// innermost is the runtime of pm's nearest Claude Code or Codex ancestor; a variable so a test can set the ancestry.
var innermost = session.Innermost

// agentSession is this command's agent session and its runtime (session.Current).
func agentSession() (id, runtime string, err error) { return session.Current(innermost) }

// sessionInbox is the inbox the pm service pushes this session's replies into (session.Inbox).
func sessionInbox() string {
	if _, runtime, err := agentSession(); err == nil {
		return session.Inbox(runtime)
	}
	return ""
}
