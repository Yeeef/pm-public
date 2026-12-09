package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Yeeef/pm/internal/work"
)

// The service's waits: a Claude Code session's pm hook ask holds one call on the service's wait socket (GET /need?id=),
// which answers once the snapshot shows the question's need with a site reply waiting or closed; an Antigravity
// session's background pm reply wait holds one call (GET /session?id=), which answers once any open non-question need
// raised by that session has an undelivered site reply or an unreported PR merge (GET /session?id=&check=1 probes
// whether a waiter is connected). Each snapshot the refresher stores wakes every waiter, so they share its one look at
// the store (every ServeCheck, at once after the writer stored a reply): a wait costs no read of the store, and the
// caller dials once per answer instead of polling. The wait socket answers pm search too (search.go).

// WaitSockName is the wait socket's file in <main checkout>/.pm/run, beside the work store's socket and no longer
// than its name, so a clone whose work socket fits the kernel's limit fits this one.
const WaitSockName = "wait.sock"

// WaitSock is the wait socket of the clone whose main checkout is main.
func WaitSock(main string) string { return filepath.Join(main, ".pm", "run", WaitSockName) }

// SessionWaitRetry is the backoff before WaitReply reconnects after a service error (down, restarting or stopping).
var SessionWaitRetry = func(tries int) time.Duration { return min(5*time.Second, time.Second<<min(tries, 3)) }

// setSnap stores snap as the one served and wakes every waiter to look at it.
func (s *server) setSnap(snap *snapshot) {
	s.snap.Store(snap)
	s.movedMu.Lock()
	close(s.moved)
	s.moved = make(chan struct{})
	s.movedMu.Unlock()
}

func (s *server) addWaiter(sid string) {
	s.waitersMu.Lock()
	s.waiters[sid]++
	s.waitersMu.Unlock()
}

func (s *server) removeWaiter(sid string) {
	s.waitersMu.Lock()
	if s.waiters[sid] <= 1 {
		delete(s.waiters, sid)
	} else {
		s.waiters[sid]--
	}
	s.waitersMu.Unlock()
}

func (s *server) sessionWaiting(sid string) bool {
	s.waitersMu.Lock()
	defer s.waitersMu.Unlock()
	return s.waiters[sid] > 0
}

// serveWaits listens on the wait socket, mode 0600, removing one a crash left (the clone's one service holds the work
// store, so no other serves it), and serves waits and searches until Run shuts down the server it returns.
func (s *server) serveWaits() (*http.Server, error) {
	sock := WaitSock(s.d.Main)
	if err := os.Remove(sock); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the wait socket: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		return nil, fmt.Errorf("the wait socket: %w", err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, fmt.Errorf("the wait socket: %w", err)
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("the wait socket: %w", err), ln.Close())
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/need", s.waitNeed)
	mux.HandleFunc("/session", s.waitSession)
	mux.HandleFunc("/search", s.search)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 30 * time.Second}
	s.spawn(func() { _ = srv.Serve(ln) }) //nolint:errcheck // ErrServerClosed, once Run closes srv
	return srv, nil
}

// waitNeed answers GET /need?id=<id> once the snapshot shows need id with a site reply waiting or closed: 200. A need
// not in the snapshot yet (raised since its last look) is waited for. A caller that hangs up ends it, and a stopping
// service answers 503, so the caller calls again.
func (s *server) waitNeed(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	id := r.URL.Query().Get("id")
	if r.URL.Path != "/need" || id == "" {
		http.Error(w, "only GET /need?id=<need id> waits", http.StatusNotFound)
		return
	}
	for {
		s.movedMu.Lock()
		moved := s.moved // taken before the look, so a snapshot stored after it wakes this wait
		s.movedMu.Unlock()
		if n := s.snap.Load().items[id]; n != nil && (n.Status == work.Closed || ReplyWaiting(n)) {
			s.logf("wait %s answered total=%dms", id, time.Since(start).Milliseconds())
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "moved\n") //nolint:errcheck // a caller gone has nothing to answer
			return
		}
		select {
		case <-moved:
		case <-r.Context().Done():
			s.logf("wait %s left total=%dms", id, time.Since(start).Milliseconds())
			return
		case <-s.done:
			http.Error(w, "the pm service is stopping", http.StatusServiceUnavailable)
			return
		}
	}
}

// sessionHasDelivery reports whether snap holds any open non-question need raised by sid with an undelivered reply or
// unreported PR merge.
func sessionHasDelivery(snap *snapshot, sid string) bool {
	if snap == nil {
		return false
	}
	for _, n := range snap.order {
		if n.Status == work.Closed || IsQuestion(n) || n.Need == nil || n.Need.RaisedBy == nil ||
			n.Need.RaisedBy.Session != sid {
			continue
		}
		if ReplyWaiting(n) || MergeWaiting(n) != "" {
			return true
		}
	}
	return false
}

// waitSession answers GET /session?id=<sid> once the snapshot shows any open non-question need raised by sid with an
// undelivered reply or unreported PR merge: 200. With &check=1 it answers at once whether a waiter is currently
// connected for sid ("waiting\n" or "idle\n").
func (s *server) waitSession(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if r.URL.Path != "/session" || id == "" {
		http.Error(w, "only GET /session?id=<session id> waits", http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("check") == "1" {
		w.WriteHeader(http.StatusOK)
		if s.sessionWaiting(id) {
			_, _ = io.WriteString(w, "waiting\n") //nolint:errcheck // a caller gone has nothing to answer
		} else {
			_, _ = io.WriteString(w, "idle\n") //nolint:errcheck // a caller gone has nothing to answer
		}
		return
	}
	start := time.Now()
	s.addWaiter(id)
	defer s.removeWaiter(id)
	for {
		s.movedMu.Lock()
		moved := s.moved // taken before the look, so a snapshot stored after it wakes this wait
		s.movedMu.Unlock()
		if sessionHasDelivery(s.snap.Load(), id) {
			s.logf("wait session %s answered total=%dms", id, time.Since(start).Milliseconds())
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "moved\n") //nolint:errcheck // a caller gone has nothing to answer
			return
		}
		select {
		case <-moved:
		case <-r.Context().Done():
			s.logf("wait session %s left total=%dms", id, time.Since(start).Milliseconds())
			return
		case <-s.done:
			http.Error(w, "the pm service is stopping", http.StatusServiceUnavailable)
			return
		}
	}
}

func waitClient(main string) *http.Client {
	sock := WaitSock(main)
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
}

func waitGet(ctx context.Context, main, rawURL, what string) (string, error) {
	c := waitClient(main)
	defer c.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("waiting on the pm service for %s: %w", what, err)
	}
	defer resp.Body.Close()                                //nolint:errcheck // read only
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096)) //nolint:errcheck // the status says what happened
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("waiting on the pm service for %s: %d %s", what, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return strings.TrimSpace(string(body)), nil
}

// WaitNeed blocks until the pm service of the clone whose main checkout is main shows need id with a site reply
// waiting or closed (nil), ctx ends, or the call fails (the service down, restarting or stopping).
func WaitNeed(ctx context.Context, main, id string) error {
	_, err := waitGet(ctx, main, "http://pm/need?id="+url.QueryEscape(id), id)
	return err
}

// WaitSession blocks until the pm service of the clone whose main checkout is main shows any open non-question need
// raised by session sid with an undelivered site reply or unreported PR merge (nil), ctx ends, or the call fails.
func WaitSession(ctx context.Context, main, sid string) error {
	_, err := waitGet(ctx, main, "http://pm/session?id="+url.QueryEscape(sid), "session "+sid)
	return err
}

// SessionWaiting probes the pm service's wait socket to report whether session sid currently has a WaitSession caller
// connected. ok is false when the wait socket cannot be reached (service not running).
func SessionWaiting(ctx context.Context, main, sid string) (waiting, ok bool) {
	body, err := waitGet(ctx, main, "http://pm/session?id="+url.QueryEscape(sid)+"&check=1", "session "+sid)
	if err != nil {
		return false, false
	}
	return body == "waiting", true
}

// TakeNeeds reads undelivered replies and merges from needs, marks each delivered in ws, and returns the formatted
// messages and all inspected need ids.
func TakeNeeds(ws work.Store, needs []work.Item, texts Texts) (out, names []string, err error) {
	for i := range needs {
		names = append(names, needs[i].ID)
		text, mark := texts.Undelivered(&needs[i])
		if text == "" {
			continue
		}
		out = append(out, text)
		if err := ws.UpdateNeed(needs[i].ID, *mark); err != nil {
			return nil, nil, err
		}
	}
	return out, names, nil
}

// ReadReplies prints undelivered replies and merges for ids (closed needs included), or when ids is empty for every
// open need raised by sid, marking them delivered. Returns notNeed (the first non-need id) if an explicit id is not
// a need in ws.
func ReadReplies(ws work.Store, ids []string, sid string, texts Texts) (text, notNeed string, err error) {
	var needs []work.Item
	if len(ids) > 0 {
		all, err := ws.Items()
		if err != nil {
			return "", "", err
		}
		byID := make(map[string]work.Item, len(all))
		for _, it := range all {
			byID[it.ID] = it
		}
		for _, id := range ids {
			it, ok := byID[id]
			if !ok || it.Type != work.Need {
				return "", id, nil
			}
			needs = append(needs, it)
		}
	} else {
		mine, err := ws.Needs(sid)
		if err != nil {
			return "", "", err
		}
		for _, it := range mine {
			if it.Status != work.Closed {
				needs = append(needs, it)
			}
		}
		sort.SliceStable(needs, func(i, j int) bool { return needs[i].ID < needs[j].ID })
	}
	out, names, err := TakeNeeds(ws, needs, texts)
	if err != nil {
		return "", "", err
	}
	if out == nil {
		what := strings.Join(names, ", ")
		if what == "" {
			what = "any open request of this session"
		}
		return "nothing undelivered on " + what, "", nil
	}
	return strings.Join(out, "\n"), "", nil
}

// takeSession opens the work store, reads undelivered replies and merges on open non-question needs raised by sid,
// marks them delivered, and closes the store.
func takeSession(openWork func() (work.Store, error), sid string, texts Texts) (text string, err error) {
	ws, err := openWork()
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, ws.Shutdown()) }()
	mine, err := ws.Needs(sid)
	if err != nil {
		return "", err
	}
	var open []work.Item
	for _, it := range mine {
		if it.Status != work.Closed && !IsQuestion(&it) {
			open = append(open, it)
		}
	}
	sort.SliceStable(open, func(i, j int) bool { return open[i].ID < open[j].ID })
	out, _, err := TakeNeeds(ws, open, texts)
	if err != nil {
		return "", err
	}
	return strings.Join(out, "\n"), nil
}

// WaitReply blocks until any open non-question need raised by sid has an undelivered reply or unreported PR merge,
// marks it delivered, and returns the formatted message. It checks once before waiting and reconnects with backoff if
// the pm service restarts.
func WaitReply(ctx context.Context, main, sid string, texts Texts, openWork func() (work.Store, error)) (string, error) {
	if text, err := takeSession(openWork, sid, texts); err == nil && text != "" {
		return text, nil
	}
	tries := 0
	for {
		err := WaitSession(ctx, main, sid)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			t := time.NewTimer(SessionWaitRetry(tries))
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return "", ctx.Err()
			}
			tries++
			continue
		}
		tries = 0
		text, err := takeSession(openWork, sid, texts)
		if err != nil {
			t := time.NewTimer(SessionWaitRetry(tries))
			select {
			case <-t.C:
			case <-ctx.Done():
				t.Stop()
				return "", ctx.Err()
			}
			tries++
			continue
		}
		if text != "" {
			return text, nil
		}
	}
}
