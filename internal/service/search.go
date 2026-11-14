package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	gosync "sync"
	"time"

	"github.com/Yeeef/pm/internal/records"
	"github.com/Yeeef/pm/internal/search"
	pmstore "github.com/Yeeef/pm/internal/store"
	"github.com/Yeeef/pm/internal/work"
)

// The service's searches: pm search asks the service, on its wait socket, for its output over the records store and
// the work store, and the service answers from the index it holds in memory (search.Index), which it builds on the
// first search after it starts and catches up at each search: no file holds it, so a restart builds it again. Its
// version is the pair the scan reads: the record files of the store's working tree, which a search reads and compares
// with the texts it indexed (the scan reads the working tree, which can differ from the store's HEAD), and the work
// store's change mark, whose move rereads the items. The design pages' dates (git log) are read again when the records
// branch's commit or the set of design pages moved. So an answer is the scan's over the stores as they are when the
// search starts, a write that ended before it included. A search under way when the service stops ends before Run
// returns (Run shuts the wait socket's server down), and one that finds the service stopping touches neither store.

// SearchRequest is what pm search sends: the query, and the pm version it runs, which must be the service's.
type SearchRequest struct {
	Version string
	Query   search.Query
}

// searcher is the service's index and the corpus it last searched; mu holds one search at a time.
type searcher struct {
	mu       gosync.Mutex
	ix       search.Index
	mark     string
	items    []work.Item
	read     bool // items were read at mark
	datesKey string
	dates    map[string]pmstore.Dates
}

// errStopping is a search that found the service stopping: it touched no store.
var errStopping = errors.New("the pm service is stopping")

// search answers POST /search: 200 and pm search's output, or 422 and the error the scan gives; 409 when the caller
// runs another pm version, 503 when the service is stopping.
func (s *server) search(w http.ResponseWriter, r *http.Request) {
	var req SearchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, MaxReply)).Decode(&req); err != nil || r.Method != http.MethodPost {
		http.Error(w, "only POST /search with a search request", http.StatusBadRequest)
		return
	}
	if req.Version != Version() {
		http.Error(w, fmt.Sprintf("the pm service runs pm %s, but this search runs pm %s", Version(), req.Version),
			http.StatusConflict)
		return
	}
	s.beforeSearch()
	start := time.Now()
	out, err := s.find(req.Query)
	switch {
	case errors.Is(err, errStopping):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	case err != nil:
		s.logf("search failed total=%dms: %v", time.Since(start).Milliseconds(), err)
		s.searched(time.Since(start)) // the catch-up ran: a first search that built the index and then failed counts
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	took := time.Since(start)
	s.logf("search total=%dms", took.Milliseconds())
	s.searched(took)
	_, _ = io.WriteString(w, out) //nolint:errcheck // a caller gone has nothing to answer
}

// stopping is errStopping once Run is stopping, else nil.
func (s *server) stopping() error {
	select {
	case <-s.done:
		return errStopping
	default:
		return nil
	}
}

// find is pm search's output for q over the store's records and the work store as they are now, from the index caught
// up to them; errStopping, before it reaches a store, once the service is stopping.
func (s *server) find(q search.Query) (string, error) {
	x := &s.searcher
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := s.stopping(); err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(s.d.Records)
	if err != nil {
		return "", err
	}
	texts, _, err := records.Texts(root)
	if err != nil {
		return "", err
	}
	recs, err := x.ix.Records(root, texts)
	if err != nil {
		return "", err
	}
	if err := s.stopping(); err != nil {
		return "", err
	}
	mark, err := s.d.Mark()
	if err != nil {
		return "", err
	}
	if !x.read || mark != x.mark {
		// the mark read before the items: a write between the two leaves items newer than mark, which the next
		// search reads again
		if snap := s.snap.Load(); snap != nil && !snap.readFailed && snap.fp == mark {
			x.items = make([]work.Item, 0, len(snap.order))
			for _, it := range snap.order {
				x.items = append(x.items, *it)
			}
		} else if err := s.stopping(); err != nil {
			return "", err
		} else if err := s.withStore("search", func(st work.Store) error {
			x.items, err = st.Items()
			return err
		}); err != nil {
			return "", err
		}
		x.mark, x.read = mark, true
	}
	if err := s.stopping(); err != nil {
		return "", err
	}
	if err := x.readDates(root, recs); err != nil {
		return "", err
	}
	return x.ix.Run(q, recs, x.items, x.dates)
}

// readDates reads the design pages' dates again when the records branch's commit moved or the design pages are
// others.
func (x *searcher) readDates(root string, recs []*records.Record) error {
	head, err := pmstore.Git(root, "rev-parse", "refs/heads/"+pmstore.Branch)
	if err != nil {
		return err
	}
	key := head
	for _, rec := range recs {
		if rec.Type() == "design" {
			key += "\x00" + rec.Rel
		}
	}
	if x.dates != nil && key == x.datesKey {
		return nil
	}
	dates, err := pmstore.DesignDates(root, recs)
	if err != nil {
		return err
	}
	x.dates, x.datesKey = dates, key
	return nil
}

// SearchTimeout bounds a search's call to the service. The first search after a start builds the index, about one
// scan's time: 0.13 s on today's store, 15 s on one core at 100× (the search-index design page); four times that is
// a service that is stuck, not slow.
var SearchTimeout = 60 * time.Second

// Search is pm search's output for q from the pm service of the clone whose main checkout is main; the error the scan
// gives for q, or why the service did not answer (ErrSearchUnreached: not listening, stopping, another version, or
// no answer within SearchTimeout).
func Search(ctx context.Context, main string, q search.Query) (string, error) {
	return post(ctx, main, SearchRequest{Version: Version(), Query: q})
}

func post(ctx context.Context, main string, sr SearchRequest) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, SearchTimeout)
	defer cancel()
	sock := WaitSock(main)
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	defer c.CloseIdleConnections()
	body, err := json.Marshal(sr)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://pm/search", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	resp, err := c.Do(req)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", fmt.Errorf("%w: the pm service did not answer pm search within %s; run pm service restart",
			ErrSearchUnreached, SearchTimeout)
	}
	if err != nil {
		return "", fmt.Errorf("%w on %s; pm search asks it there: run pm service restart (%w)", ErrSearchUnreached, sock,
			err)
	}
	defer resp.Body.Close() //nolint:errcheck // read only
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSearchUnreached, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return string(out), nil
	case http.StatusUnprocessableEntity:
		return "", fmt.Errorf("%s", strings.TrimSuffix(string(out), "\n"))
	}
	return "", fmt.Errorf("%w: %d %s", ErrSearchUnreached, resp.StatusCode, strings.TrimSpace(string(out)))
}

// ErrSearchUnreached is a search the pm service did not answer.
var ErrSearchUnreached = errors.New("the pm service does not answer")
