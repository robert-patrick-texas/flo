package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
	"github.com/robert-patrick-texas/flo/internal/client"
	"github.com/robert-patrick-texas/flo/internal/format"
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
	if q == nil {
		q = url.Values{}
	}
	var last list[T]
	items, err := inPages(most, pageSize, func(most int, cursor string) (_ []T, _ string, err error) {
		q.Set("limit", strconv.Itoa(most))
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		last, err = do[list[T]](ctx, a, http.MethodGet, path+"?"+q.Encode(), nil)
		return last.Items, last.Next, err
	})
	last.Items = items
	return last, err
}

// inPages asks for page after page until it has as many rows as limit, or all. The cursor keeps what the first page fixed.
func inPages[T any](limit, page int, ask func(most int, cursor string) ([]T, string, error)) ([]T, error) {
	all, cursor := []T{}, ""
	for {
		items, next, err := ask(min(page, limit-len(all)), cursor)
		if err != nil {
			return all, err
		}
		all, cursor = append(all, items...), next
		if next == "" || len(items) == 0 || len(all) >= limit {
			return all, nil
		}
	}
}

// distinct leaves out a row that is there already. In a list by size a late flow can move rows to the next page while flo reads, and what moved up then stands on no page.
func distinct[T any, K comparable](items []T, info *apitypes.Info, about func(T) K) []T {
	seen := map[K]bool{}
	out := slices.DeleteFunc(items, func(x T) bool {
		k := about(x)
		was := seen[k]
		seen[k] = true
		return was
	})
	if len(out) < len(items) {
		info.Coverage.Notes = append(info.Coverage.Notes, "New flows changed the order while flo read the list, so a row can be missing. Ask again.")
	}
	return out
}

// cut says that a list has more than it shows.
func (l list[T]) cut() []string {
	if l.Next == "" {
		return nil
	}
	return []string{fmt.Sprintf("These are the first %s of %s. For more, give a larger --limit.", format.Count(float64(len(l.Items))), format.Count(float64(l.Total)))}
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
		if name != "" && slices.ContainsFunc(names(x), func(n string) bool { return strings.EqualFold(n, name) }) {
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

// address gives a typed address as the answers of flo have it, or that of a host name. The search box reads the name, so it means the same as with --host.
func (a *App) address(ctx context.Context, typed string) (string, error) {
	if at, err := netip.ParseAddr(typed); err == nil {
		return at.Unmap().String(), nil
	}
	none := usage("%q is not an address or the name of a host. Write one such as 192.0.2.73, 2001:db8::1 or a name that flo top hosts shows", typed)
	if typed == "" || strings.HasPrefix(typed, "-") {
		return "", none
	}
	parsed, err := do[apitypes.Parsed](ctx, a, http.MethodPost, "/search/parse", apitypes.SearchText{Text: hostWord(typed)})
	if err != nil {
		return "", err
	}
	if len(parsed.Mistakes) > 0 || len(parsed.Terms) != 1 || parsed.Terms[0].Field != "host" || len(parsed.Terms[0].Values) == 0 {
		return "", none
	}
	found := parsed.Terms[0].Values
	if len(found) > 1 {
		return "", usage("%s has several addresses. Name one of them: %s", typed, format.Some(found, 10))
	}
	return found[0], nil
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
