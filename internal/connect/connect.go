// Package connect reads the systems and files that tell flo about addresses: Infoblox, the address lists of cloud
// providers, AS data, and the NAT rules of a Palo Alto firewall. It only reads. flo-worker
// compares what it gives with what is there, and publishes. README.md has the options of each kind.
package connect

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Source is one row of the table source, with its secret open.
type Source struct {
	Kind, Name, Address, User, Secret string
	Options                           map[string]any
}

// Kinds are the sources that New reads.
var Kinds = []string{"infoblox", "provider", "as-data"}

// Files reads the files that are no CSV, by the kind of the import.
var Files = map[string]func(context.Context, []byte) (*model.Import, error){
	"palo-alto": func(ctx context.Context, content []byte) (*model.Import, error) {
		return ReadFirewall(ctx, bytes.NewReader(content), time.Now())
	},
}

// longest is the time that one read of a source may take, all pages together.
const longest = 10 * time.Minute

// reader makes a function an Importer, with the time limit that all have.
type reader func(context.Context) (*model.Import, error)

func (r reader) ReadSource(ctx context.Context) (*model.Import, error) {
	ctx, stop := context.WithTimeout(ctx, longest)
	defer stop()
	return r(ctx)
}

// New gives what reads a source. web is the client for what leaves the server: it knows the proxy and the
// certificate of the company. Infoblox is asked without the proxy. The kinds hirdir and vakr are in package imports.
func New(s Source, web *http.Client) (model.Importer, error) {
	var read reader
	var err error
	switch s.Kind {
	case "infoblox":
		read, err = newInfoblox(s, web)
	case "provider":
		read, err = newProvider(s, web)
	case "as-data":
		read, err = newFile(s, web, ReadAS)
	case "palo-alto":
		// A run on a schedule can publish with nobody looking, and a wrong scope changes what counts as outside.
		err = errors.New("a person approves what the rules of a firewall suggest, so flo does not read them on a schedule: import the file with flo import palo-alto FILE")
	default:
		err = fmt.Errorf("flo has no connector of the kind %q", s.Kind)
	}
	if err != nil {
		return nil, err
	}
	return reader(func(ctx context.Context) (*model.Import, error) {
		out, err := read(ctx)
		if err != nil {
			return nil, err
		}
		for i := range out.Ranges {
			out.Ranges[i].Source = s.Name
		}
		return out, nil
	}), nil
}

// options reads the options of a source. One that its kind does not have is refused: it is a typing mistake.
func options(s Source, into any) error {
	text, err := json.Marshal(s.Options)
	if err != nil {
		return err
	}
	if s.Options == nil {
		text = []byte("{}")
	}
	if err := json.Unmarshal(text, into, json.RejectUnknownMembers(true)); err != nil {
		var wrong *json.SemanticError
		if errors.As(err, &wrong) && wrong.JSONPointer != "" {
			return fmt.Errorf("the option %s is not one that a source of the kind %s has, or its value has the wrong form", strings.TrimPrefix(string(wrong.JSONPointer), "/"), s.Kind)
		}
		return fmt.Errorf("the options cannot be read: %w", err)
	}
	return nil
}
