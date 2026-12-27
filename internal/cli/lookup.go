package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
)

// list is a page of any list of the API, or several pages joined.
type list[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next,omitempty"`
	Total int64  `json:"total"`
}

// pageSize is the most that one page of the API holds.
const pageSize = 1000

// everything is for a list of settings: more routers or sites than flo can have.
const everything = 100_000

// pages reads a list page by page, up to most things. Next is empty when that was all of it.
func pages[T any](ctx context.Context, a *App, path string, q url.Values, most int) (list[T], error) {
	all := list[T]{Items: []T{}}
	api, err := a.API()
	if err != nil {
		return all, err
	}
	if q == nil {
		q = url.Values{}
	}
	for {
		q.Set("limit", strconv.Itoa(min(pageSize, most-len(all.Items))))
		var page list[T]
		if err := api.Do(ctx, http.MethodGet, path+"?"+q.Encode(), nil, &page); err != nil {
			return all, err
		}
		all.Items, all.Next, all.Total = append(all.Items, page.Items...), page.Next, page.Total
		if page.Next == "" || len(page.Items) == 0 || len(all.Items) >= most {
			return all, nil
		}
		q.Set("cursor", page.Next)
	}
}

// cut says that a list has more than it shows.
func (l list[T]) cut() []string {
	if l.Next == "" {
		return nil
	}
	return []string{fmt.Sprintf("These are the first %s of %s. For more, give a larger --limit.", count(float64(len(l.Items))), count(float64(l.Total)))}
}

// byName finds the one thing of a list that has this name. Upper and lower case are the same.
func byName[T any](ctx context.Context, a *App, path string, q url.Values, word, name string, names func(T) []string) (T, error) {
	var none T
	if q == nil {
		q = url.Values{}
	}
	q.Set("find", name)
	found, err := pages[T](ctx, a, path, q, everything)
	if err != nil {
		return none, err
	}
	for _, x := range found.Items {
		if slices.ContainsFunc(names(x), func(n string) bool { return strings.EqualFold(n, name) }) {
			return x, nil
		}
	}
	return none, usage("there is no %s %s", word, name)
}

func (a *App) router(ctx context.Context, name string) (apitypes.Router, error) {
	return byName(ctx, a, "/routers", url.Values{"state": {"all"}}, "router", name, func(r apitypes.Router) []string { return []string{r.Name, r.Address} })
}

func (a *App) site(ctx context.Context, code string) (apitypes.Site, error) {
	return byName(ctx, a, "/sites", nil, "site", code, func(s apitypes.Site) []string { return []string{s.Code} })
}

// interfaceOf reads ROUTER:NAME. The name of an interface can hold a colon, and that of a router cannot.
func (a *App) interfaceOf(ctx context.Context, name string) (apitypes.Interface, error) {
	router, port, ok := strings.Cut(name, ":")
	if !ok {
		return apitypes.Interface{}, usage("write the interface as ROUTER:NAME, such as s01-wan-r01:Te0/0/0")
	}
	r, err := a.router(ctx, router)
	if err != nil {
		return apitypes.Interface{}, err
	}
	q := url.Values{"router": {strconv.FormatInt(r.Id, 10)}, "find": {port}}
	found, err := pages[apitypes.Interface](ctx, a, "/interfaces", q, everything)
	if err != nil {
		return apitypes.Interface{}, err
	}
	for _, x := range found.Items {
		if x.Router.Name == r.Name && strings.EqualFold(x.Name, port) {
			return x, nil
		}
	}
	return apitypes.Interface{}, usage("%s has no interface %s. To see them: flo routers interfaces %[1]s", r.Name, port)
}

// do asks one question that needs no pages.
func do[T any](ctx context.Context, a *App, method, path string, in any) (T, error) {
	var out T
	api, err := a.API()
	if err != nil {
		return out, err
	}
	err = api.Do(ctx, method, path, in, &out)
	return out, err
}

// send is for a route that answers with nothing.
func send(ctx context.Context, a *App, method, path string, in any) error {
	api, err := a.API()
	if err != nil {
		return err
	}
	return api.Do(ctx, method, path, in, nil)
}

// serverVersion needs no database, so it gives up soon.
func (a *App) serverVersion(ctx context.Context) (apitypes.Version, error) {
	ctx, stop := context.WithTimeout(ctx, client.Quick)
	defer stop()
	return do[apitypes.Version](ctx, a, http.MethodGet, "/version", nil)
}

// zone is the time zone of flo: people type and read times in it, as on the web pages.
func (a *App) zone(ctx context.Context) (*time.Location, error) {
	if a.tz != nil {
		return a.tz, nil
	}
	v, err := a.serverVersion(ctx)
	if err != nil {
		return nil, err
	}
	a.tz, err = time.LoadLocation(v.TimeZone)
	return a.tz, err
}

// poll asks each second until the answer is one that stays.
func poll[T any](ctx context.Context, a *App, path string, ended func(T) bool) (T, error) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		x, err := do[T](ctx, a, http.MethodGet, path, nil)
		if err != nil || ended(x) {
			return x, err
		}
		select {
		case <-ctx.Done():
			return x, ctx.Err()
		case <-tick.C:
		}
	}
}

// job waits for a job, and tells on standard error how far it is. A job that does not end well is an error.
func (a *App) job(ctx context.Context, id int64) (apitypes.Job, error) {
	api, err := a.API()
	if err != nil {
		return apitypes.Job{}, err
	}
	told := -1
	job, err := api.WaitJob(ctx, id, func(j apitypes.Job) {
		if tenth := int(j.Progress * 10); j.State == apitypes.JobStateRunning && tenth > told {
			told = tenth
			fmt.Fprintf(a.Err, "Job %d: %d%% done\n", id, tenth*10)
		}
	})
	switch {
	case ctx.Err() != nil:
		return job, fmt.Errorf("you stopped waiting. Job %d goes on: the page Admin shows how far it is", id)
	case err != nil:
		return job, fmt.Errorf("nobody knows how job %d goes: %w", id, err)
	case job.State != apitypes.JobStateDone:
		return job, fmt.Errorf("job %d ended as %s. %s", id, job.State, job.Error)
	}
	return job, nil
}

// confirm asks before a change. Without a person at the other end nothing is read, and that is a no.
func (a *App) confirm(yes bool, question string) error {
	if yes {
		return nil
	}
	fmt.Fprintf(a.Err, "%s [y/N] ", question)
	answer, _ := bufio.NewReader(io.LimitReader(a.In, 100)).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	if !strings.HasSuffix(answer, "\n") {
		fmt.Fprintln(a.Err)
	}
	return errors.New("nothing is changed. To go on without a question, give --yes")
}
