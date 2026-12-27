package alerts

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/safetext"
)

// message is what leaves the server. A webhook gets it as JSON: chat services show the field text.
type message struct {
	Text     string     `json:"text"`
	Event    string     `json:"event"` // opened, closed or test
	Alert    int64      `json:"alert,omitempty"`
	Kind     string     `json:"kind,omitempty"`
	Severity string     `json:"severity"`
	Title    string     `json:"title,omitempty"`
	Why      string     `json:"why,omitempty"`
	OpenedAt *time.Time `json:"opened_at,omitempty"`
	ClosedAt *time.Time `json:"closed_at,omitempty"`
	At       time.Time  `json:"at"` // when it opened or closed
	Link     string     `json:"link,omitempty"`
}

func messageOf(id int64, about, severity, kind string, opened time.Time, closed *time.Time, address string) message {
	m := message{Event: about, Alert: id, Kind: kind, Severity: severity, OpenedAt: new(opened.UTC()), At: opened.UTC()}
	if about == "closed" && closed != nil {
		m.At, m.ClosedAt = closed.UTC(), new(closed.UTC())
	}
	if address != "" {
		m.Link = strings.TrimSuffix(address, "/") + "/alerts?alert=" + strconv.FormatInt(id, 10)
	}
	return m
}

// fill adds the words. About a restricted alert nobody outside learns more than that there is one: neither the range, nor the
// name of the rule, nor its kind (D-26).
func (m *message) fill(title string, d *detail, restricted bool) {
	why := sentences(d.Why, d.More)
	switch {
	case restricted:
		m.Kind, m.Title, m.Text = "", "", "An alert "+m.Event+" that only operators and admins may read. Sign in to flo to see it."
	case m.Event == "closed" && d.Ended != "": // whoever reads "Ended" believes that all is well again
		m.Title, m.Text = title, "Closed: "+title+". "+d.Ended
	case m.Event == "closed":
		m.Title, m.Text = title, "Ended: "+title+"."
	default:
		m.Title, m.Why, m.Text = title, why, sentences(strings.ToUpper(m.Severity[:1])+m.Severity[1:]+": "+title+".", why)
	}
	m.Text = sentences(m.Text, m.Link)
}

// noRedirect: a message goes where the admin said, and nowhere else.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// sendWebhook posts a message. The address holds a token more often than not, so no error names it.
func sendWebhook(ctx context.Context, client *http.Client, address, key string, m message) error {
	if address == "" {
		return errors.New("the webhook has no address")
	}
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return errors.New("the address of the webhook is not one that flo can use")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "flo")
	if key != "" {
		h := hmac.New(sha256.New, []byte(key))
		h.Write(body)
		req.Header.Set("X-Flo-Signature", "sha256="+hex.EncodeToString(h.Sum(nil)))
	}
	one := http.Client{}
	if client != nil {
		one = *client
	}
	one.CheckRedirect = noRedirect
	res, err := one.Do(req)
	if err != nil {
		if u, ok := errors.AsType[*url.Error](err); ok {
			err = u.Err // the text of url.Error has the whole address
		}
		return fmt.Errorf("the webhook does not answer: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("the webhook answered %d and not 200", res.StatusCode)
	}
	return nil
}

const (
	// daemon is the facility of syslog for a service.
	daemon = 3
	// maxSyslog is what every receiver takes in one message (RFC 5424, section 6.1).
	maxSyslog = 2048
)

// levels are the severities of syslog.
var levels = map[string]int{"critical": 2, "warning": 4}

// syslogLine writes a message as RFC 5424 wants it.
func syslogLine(m message, host string) []byte {
	level, there := levels[m.Severity]
	if m.Event != "opened" || !there {
		level = 5 // notice
	}
	text := strings.ReplaceAll(safetext.Terminal(m.Text), "\n", " ")
	line := fmt.Sprintf("<%d>1 %s %s flo - %s - %s", daemon*8+level, m.At.UTC().Format("2006-01-02T15:04:05.000Z"), host, m.Event, text)
	if len(line) > maxSyslog {
		line = strings.ToValidUTF8(line[:maxSyslog], "")
	}
	return []byte(line)
}

// sendSyslog sends a message to udp://host:port or tcp://host:port. Over UDP nobody can say whether it arrived.
func sendSyslog(ctx context.Context, address string, m message) error {
	u, err := url.Parse(address)
	if err != nil || u.Port() == "" || u.Scheme != "udp" && u.Scheme != "tcp" {
		return errors.New("the address for syslog is not one such as udp://syslog.example.com:514")
	}
	host, err := os.Hostname()
	if err != nil {
		host = "-"
	}
	line := syslogLine(m, host)
	if u.Scheme == "tcp" {
		line = append([]byte(strconv.Itoa(len(line))+" "), line...) // RFC 6587: the length comes first
	}
	c, err := new(net.Dialer).DialContext(ctx, u.Scheme, u.Host)
	if err != nil {
		return fmt.Errorf("syslog does not answer: %w", err)
	}
	end, _ := ctx.Deadline() // send gives every message one
	err = c.SetDeadline(end)
	if err == nil {
		_, err = c.Write(line)
	}
	if err = errors.Join(err, c.Close()); err != nil {
		return fmt.Errorf("syslog did not take the message: %w", err)
	}
	return nil
}
