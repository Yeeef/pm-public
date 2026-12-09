package cli

import (
	"context"
	"fmt"
	"github.com/Yeeef/pm/internal/config"
	"github.com/Yeeef/pm/internal/service"
	"github.com/Yeeef/pm/internal/store"
	"github.com/Yeeef/pm/internal/work"
	"os/signal"
	"strconv"
	"syscall"
)

// noteAuthor is who a note pm writes is by: this session, else the owner at a shell.
func noteAuthor() string {
	if s := currentSession(); s != "" {
		return s
	}
	return "owner"
}

// closeAction closes an action or PR review as done, once the session saw it done; a review closed without "merged
// as <sha>" takes that reason later (restampReview).
func closeAction(e *env, r *repo, need *work.Item, reason string) (string, error) {
	id := need.ID
	if need.Status == work.Closed {
		return restampReview(e, r, need, reason)
	}
	if err := refuseUnread(need); err != nil {
		return "", err
	}
	if m := mergedAs.FindStringSubmatch(reason); m != nil && need.Need != nil && need.Need.Review != nil {
		if _, err := mergeOf(e, need.Need.Review.PR, "merged as", m[1], false); err != nil { // another repo's PR
			return "", err
		}
	}
	if err := r.checkPlanned(nil, r.with(closedCopy(need, reason))); err != nil {
		return "", err
	}
	ws, err := e.work()
	if err != nil {
		return "", err
	}
	if err := ws.Close(id, reason, work.Done, closer(need)); err != nil {
		return "", err
	}
	return fmt.Sprintf("closed action %s: %s", id, reason), nil
}

// restampReview gives a PR review closed without "merged as <sha>" (its PR merged into a stacked base) that reason
// once sha is on the remote's main (for another repo's PR, its merge commit: mergeOf), so its sprint can close; the
// old reason stays after it. Any other closed action is refused.
func restampReview(e *env, r *repo, need *work.Item, reason string) (string, error) {
	id, old := need.ID, need.CloseReason
	if need.Need == nil || need.Need.Kind != work.Review || need.Resolution != work.Done || mergedAs.MatchString(old) {
		return "", refuse("action %s is already closed", id)
	}
	m := mergedAs.FindStringSubmatch(reason)
	if m == nil {
		return "", refuse("review %s is closed as %s, without 'merged as <sha>'; once its work is on main, restamp it "+
			"with pm need close %s --reason \"merged as <sha>\"", id, strconv.Quote(old), id)
	}
	if _, err := mergeOf(e, need.Need.Review.PR, "merged as", m[1], true); err != nil {
		return "", err
	}
	reason += "; first closed as: " + old
	planned := *need
	planned.CloseReason = reason
	if err := r.checkPlanned(nil, r.with(planned)); err != nil {
		return "", err
	}
	ws, err := e.work()
	if err != nil {
		return "", err
	}
	if err := ws.SetCloseReason(id, reason); err != nil {
		return "", err
	}
	return fmt.Sprintf("restamped review %s: %s", id, reason), nil
}

// ---------------------------------------------------------------- pm reply read

func cmdReplyRead(e *env, p *Parsed) (string, error) {
	if _, err := store.CodeRoot(e.here, e.records); err != nil {
		return "", err
	}
	cfg, err := config.Load(e.here)
	if err != nil {
		return "", err
	}
	ws, err := e.work()
	if err != nil {
		return "", err
	}
	ids := dedupe(p.Values["ids"])
	sid := ""
	if len(ids) == 0 {
		sid = currentSession()
		if sid == "" {
			return "", refuse("name the requests to read: pm reply read <id>…; without %s, %s or %s pm cannot tell which requests this session raised", sessionEnv, codexSessionEnv, antigravitySessionEnv)
		}
	}
	texts := service.Texts{Main: store.MainOf(e.records), Remote: cfg.Remote, MainBranch: cfg.MainBranch}
	text, bad, err := service.ReadReplies(ws, ids, sid, texts)
	if err != nil {
		return "", err
	}
	if bad != "" {
		return "", refuse("%s is not a request to the owner (a need in the work store)", bad)
	}
	return text, nil
}

// ---------------------------------------------------------------- pm reply wait

func cmdReplyWait(e *env, _ *Parsed) (string, error) {
	if _, err := store.CodeRoot(e.here, e.records); err != nil {
		return "", err
	}
	cfg, err := config.Load(e.here)
	if err != nil {
		return "", err
	}
	sid := currentSession()
	if sid == "" {
		return "", refuse("no agent session: set %s, %s or %s so pm knows which session's requests to wait for", sessionEnv, codexSessionEnv, antigravitySessionEnv)
	}
	main := store.MainOf(e.records)
	texts := service.Texts{Main: main, Remote: cfg.Remote, MainBranch: cfg.MainBranch}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return service.WaitReply(ctx, main, sid, texts, func() (work.Store, error) { return OpenWork(main) })
}
