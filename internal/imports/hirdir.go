package imports

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// hirdirReader reads the bundle from a file on this server or from hirdir itself.
type hirdirReader struct {
	path string
	from *caller
}

// bundlePath is where hirdir gives the bundle for flo. A source may name another path.
const bundlePath = "/api/v1/exports/netops"

func (i *Imports) hirdir(s Source) (model.Importer, error) {
	if strings.HasPrefix(s.Address, "/") {
		return hirdirReader{path: s.Address}, nil
	}
	c, err := i.caller(s)
	return hirdirReader{from: c}, err
}

func (h hirdirReader) read(ctx context.Context) (*data, error) {
	if h.path != "" {
		f, err := os.Open(h.path)
		if err != nil {
			return nil, fmt.Errorf("the file of the source cannot be read: %w", err)
		}
		defer f.Close()
		content, err := io.ReadAll(io.LimitReader(f, maxAnswer))
		if err != nil {
			return nil, err
		}
		return readBundle(content)
	}
	path, query := "", url.Values(nil)
	if h.from.base.Path == "" || h.from.base.Path == "/" {
		path, query = bundlePath, url.Values{"audience": {audience}}
	}
	content, err := h.from.get(ctx, path, query)
	if err != nil {
		return nil, err
	}
	return readBundle(content)
}

// ReadSource gives the part of the bundle that a model.Import can hold.
func (h hirdirReader) ReadSource(ctx context.Context) (*model.Import, error) {
	d, err := h.read(ctx)
	if err != nil {
		return nil, err
	}
	return &d.Import, nil
}
