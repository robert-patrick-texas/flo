// Package client asks flo-api. The command line, the text interface, doctor and the health check use it.
package client

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/apitypes"
)

// maxAnswer is more than any answer that is not a file.
const maxAnswer = 256 << 20

// longest is the wait for any answer: a question can wait in line for query.timeout and then run for it, and that is 10
// minutes at most. Quick is for a question that needs no flow database: the caller gives it with its context.
const (
	longest = 21 * time.Minute
	Quick   = 10 * time.Second
)

// ErrAway wraps every error of an API that does not answer.
var ErrAway = errors.New("flo-api does not answer")

// Client asks one server.
type Client struct {
	base  string
	token string
	where string
	http  *http.Client
}

// Socket asks the API of this server over its Unix socket. root is an admin there.
func Socket(path string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", path)
	}
	return &Client{base: "http://flo", where: path, http: &http.Client{Transport: &http.Transport{DialContext: dial, ResponseHeaderTimeout: longest}}}
}

// Server asks the API at a URL, with a service token.
func Server(url, token string) *Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = longest
	return &Client{base: strings.TrimSuffix(url, "/"), token: token, where: url, http: &http.Client{Transport: t}}
}

// Do sends in as JSON, or nothing when in is nil, and reads the answer into out, unless out is nil. path
// begins after /api/v1. When the API says no, the error is an apitypes.Problem.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	ctx, stop := context.WithTimeout(ctx, longest) // for the whole answer: the others stream, and only wait so long for its start
	defer stop()
	resp, err := c.send(ctx, method, path, in)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	if err := apitypes.Read(io.LimitReader(resp.Body, maxAnswer), out, false); err != nil {
		if ctx.Err() != nil {
			return c.away(ctx, err)
		}
		return fmt.Errorf("the answer to %s %s has another form than this program knows. Is the server of another version? %w", method, path, err)
	}
	return nil
}

// Download copies the answer as it is, for an export or a CSV.
func (c *Client) Download(ctx context.Context, path string, w io.Writer) error {
	resp, err := c.send(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, resp.Body)
	return err
}

// Live reads GET /live and calls got for each event, until ctx ends or got gives an error.
func (c *Client) Live(ctx context.Context, got func(event string, data []byte) error) error {
	resp, err := c.send(ctx, http.MethodGet, "/live", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	event := ""
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		name, value, _ := strings.Cut(lines.Text(), ": ")
		switch name {
		case "event":
			event = value
		case "data":
			if err := got(event, []byte(value)); err != nil {
				return err
			}
		}
	}
	return lines.Err()
}

func (c *Client) send(ctx context.Context, method, path string, in any) (*http.Response, error) {
	body := new(bytes.Buffer)
	if in != nil {
		if err := apitypes.Write(body, in); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.away(ctx, err)
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, problem(resp)
}

// away tells a server that does not answer from a question that the person stopped.
func (c *Client) away(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	if slow, ok := errors.AsType[net.Error](err); ok && slow.Timeout() {
		return fmt.Errorf("%w in time at %s: look at systemctl status flo-api there", ErrAway, c.where)
	}
	return fmt.Errorf("%w at %s: %w", ErrAway, c.where, err)
}

func problem(resp *http.Response) error {
	var p apitypes.Problem
	if err := apitypes.Read(io.LimitReader(resp.Body, 1<<20), &p, false); err != nil || p.Title == "" {
		return fmt.Errorf("%w: it said %s, and not in the form of flo. Is it another server?", ErrAway, resp.Status)
	}
	return p
}

// WaitJob asks for a job until it ends. progress may be nil.
func (c *Client) WaitJob(ctx context.Context, id int64, progress func(apitypes.Job)) (apitypes.Job, error) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var job apitypes.Job
		if err := c.Do(ctx, http.MethodGet, fmt.Sprintf("/jobs/%d", id), nil, &job); err != nil {
			return job, err
		}
		if progress != nil {
			progress(job)
		}
		if job.State != apitypes.JobStateWaiting && job.State != apitypes.JobStateRunning {
			return job, nil
		}
		select {
		case <-ctx.Done():
			return job, ctx.Err()
		case <-tick.C:
		}
	}
}
