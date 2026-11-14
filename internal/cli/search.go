package cli

import (
	"context"
	"errors"
	"strconv"

	"github.com/Yeeef/pm/internal/search"
	"github.com/Yeeef/pm/internal/service"
	"github.com/Yeeef/pm/internal/store"
)

// cmdSearch is pm search: the pm service's answer from the index it holds over the records, the items and the design
// pages' dates (service.Search), which internal/search ranks and prints. A service that does not answer gets the
// refusal every command's connection to it gives, the service down or running another pm.
func cmdSearch(e *env, p *Parsed) (string, error) {
	n := 10 // -n's default
	if v := p.Get("limit"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			return "", err
		}
	}
	q := search.Query{Terms: p.Values["words"], Kinds: p.Values["kind"], Project: p.Get("project"), N: n}
	if err := search.Check(q); err != nil {
		return "", err
	}
	out, err := service.Search(context.Background(), store.MainOf(e.records), q)
	if errors.Is(err, service.ErrSearchUnreached) {
		if _, werr := e.work(); werr != nil {
			return "", werr
		}
	}
	return out, err
}
