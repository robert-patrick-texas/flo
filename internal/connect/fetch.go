package connect

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	// maxFile is the most that flo reads of AS data, unpacked, and of a firewall's configuration: a full table of the Internet has
	// some 200 MB.
	maxFile = 512 << 20
	// maxList is the most of an address list or of the extract of a firewall. The longest list, of Azure, has some 5 MB.
	maxList = 32 << 20
)

// newFile reads a source that is one file, on this server or at a URL.
func newFile(s Source, web *http.Client, read func(io.Reader) (*model.Import, error)) (reader, error) {
	if err := options(s, &struct{}{}); err != nil {
		return nil, err
	}
	if s.Address == "" {
		return nil, errors.New("the source has no address: give the path of a file on this server, or a URL")
	}
	return func(ctx context.Context) (*model.Import, error) {
		f, err := open(ctx, web, s.Address, maxFile)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return read(f)
	}, nil
}

// file is an open file or answer, unpacked and with a limit.
type file struct {
	io.Reader
	io.Closer
}

// open opens a path or a URL. A file that gzip packed is unpacked, whatever its name is.
func open(ctx context.Context, web *http.Client, address string, most int64) (io.ReadCloser, error) {
	var in io.ReadCloser
	var err error
	if strings.HasPrefix(address, "/") {
		in, err = openPath(address)
	} else {
		in, err = get(ctx, careful(web, false), address, nil)
	}
	if err != nil {
		return nil, err
	}
	out, err := unpacked(in, most)
	if err != nil {
		in.Close()
		return nil, err
	}
	return file{out, in}, nil
}

func openPath(path string) (io.ReadCloser, error) {
	about, err := os.Stat(path) // before the open, which waits for ever at a pipe
	if err != nil {
		return nil, fmt.Errorf("the file cannot be read: %w", err)
	}
	if !about.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", path)
	}
	return os.Open(path)
}

func unpacked(in io.Reader, most int64) (io.Reader, error) {
	b := bufio.NewReader(in)
	if head, _ := b.Peek(2); string(head) != "\x1f\x8b" {
		return &limited{b, most, tooLarge(most)}, nil
	}
	z, err := gzip.NewReader(b)
	if err != nil {
		return nil, fmt.Errorf("the file cannot be unpacked: %w", err)
	}
	return &limited{z, most, tooLarge(most)}, nil
}

// limited gives an error, and not the end, where there is more than flo reads: a part of a file is never taken for the whole.
type limited struct {
	in   io.Reader
	left int64
	err  error
}

func tooLarge(most int64) error { return fmt.Errorf("the file is larger than %d MB", most>>20) }

func (l *limited) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, l.err
	}
	n, err := l.in.Read(p[:min(int64(len(p)), l.left+1)])
	if l.left -= int64(n); l.left < 0 {
		return n - 1, l.err
	}
	return n, err
}

// direct gives a client that asks no proxy: for what stands inside the enterprise. The proxy is for what leaves the server.
func direct(web *http.Client) *http.Client {
	c := *web
	if c.Transport == nil {
		c.Transport = http.DefaultTransport
	}
	if t, ok := c.Transport.(*http.Transport); ok {
		t = t.Clone()
		t.Proxy = nil
		c.Transport = t
	}
	return &c
}

// careful gives a client that follows an answer to another address only where that is safe.
func careful(web *http.Client, secret bool) *http.Client {
	c := *web
	c.CheckRedirect = func(next *http.Request, before []*http.Request) error {
		switch {
		case secret:
			return errors.New("it sends flo to another address, and flo gives the password to no other: use that address, if it is right")
		case len(before) > 5:
			return errors.New("it sends flo from one address to the next without an end")
		case before[0].URL.Scheme == "https" && next.URL.Scheme != "https":
			return errors.New("it sends flo to an address without https")
		}
		return nil
	}
	return &c
}

// get asks for one URL. An error names the server, and never the whole address: a token can stand in it.
func get(ctx context.Context, web *http.Client, address string, prepare func(*http.Request)) (io.ReadCloser, error) {
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || ask.URL.Host == "" {
		return nil, errors.New("the address of the source is neither a URL nor the path of a file")
	}
	ask.Header.Set("User-Agent", "flo")
	if prepare != nil {
		prepare(ask)
	}
	host := ask.URL.Host
	answer, err := web.Do(ask)
	if err != nil {
		var wrap *url.Error
		if errors.As(err, &wrap) {
			err = wrap.Err
		}
		var untrusted *tls.CertificateVerificationError
		if errors.As(err, &untrusted) {
			return nil, fmt.Errorf("flo does not trust the certificate of %s: put the certificate of your company in the option network.ca_file. %w", host, err)
		}
		return nil, fmt.Errorf("%s does not answer: %w", host, err)
	}
	if answer.StatusCode == http.StatusOK {
		return answer.Body, nil
	}
	defer answer.Body.Close()
	return nil, refusal(host, answer)
}

// refusal says why a server did not give what flo asked for, and what to do.
func refusal(host string, answer *http.Response) error {
	next := "look at the address of the source"
	switch answer.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		next = "look at the user, the password and its rights"
	case http.StatusTooManyRequests:
		next = "read this source less often: once a day is enough for an address list"
	}
	if answer.StatusCode >= 500 {
		next = "flo tries again at the next time"
	}
	said := ""
	if text := errorText(answer.Body); text != "" {
		said = " (" + text + ")"
	}
	return fmt.Errorf("%s answered %s%s: %s", host, answer.Status, said, next)
}
