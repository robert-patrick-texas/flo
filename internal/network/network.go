// Package network makes the HTTP client for what leaves this server, from the options network.*.
package network

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/robert-patrick-texas/flo/internal/config"
)

// Client goes through the proxy with its password, but for what goes without it, and trusts the certificate of the company beside
// those of the system.
func Client(c *config.Config) (*http.Client, error) {
	roots, err := Roots(c.Text("network.ca_file"))
	if err != nil {
		return nil, err
	}
	proxy, err := proxyOf(c)
	if err != nil {
		return nil, err
	}
	without := c.List("network.no_proxy")
	return &http.Client{
		Transport: &http.Transport{
			Proxy: func(r *http.Request) (*url.URL, error) {
				if proxy == nil || direct(r.URL.Hostname(), without) {
					return nil, nil
				}
				return proxy, nil
			},
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
			TLSClientConfig:       &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ForceAttemptHTTP2:     true,
		},
		// GitHub sends a download on to another of its servers. Never from https to http.
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) >= 5 {
				return fmt.Errorf("the answer points to %s", r.URL.Redacted())
			}
			return nil
		},
	}, nil
}

// Roots are the certificates of the system, and that of the company from the file of the option network.ca_file. "": there is none.
func Roots(file string) (*x509.CertPool, error) {
	roots, err := x509.SystemCertPool()
	if err != nil || file == "" {
		return roots, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the certificate of the option network.ca_file cannot be read: %w", err)
	}
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("the option network.ca_file: %s holds no certificate in the form PEM", file)
	}
	return roots, nil
}

func proxyOf(c *config.Config) (*url.URL, error) {
	text := c.Text("network.https_proxy")
	if text == "" {
		return nil, nil
	}
	proxy, err := url.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("the option network.https_proxy: %w", err)
	}
	if file := c.Text("network.proxy_password_file"); file != "" {
		password, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("the password of the proxy cannot be read: %w", err)
		}
		proxy.User = url.UserPassword(proxy.User.Username(), strings.TrimSpace(string(password)))
	}
	return proxy, nil
}

// direct says whether a host is on the list of those that are reached without the proxy: a name with all below it, an
// address, or a prefix.
func direct(host string, without []string) bool {
	host = strings.ToLower(host)
	addr, _ := netip.ParseAddr(host)
	for _, w := range without {
		w = strings.ToLower(strings.TrimPrefix(w, "."))
		if p, err := netip.ParsePrefix(w); err == nil && addr.IsValid() && p.Contains(addr.Unmap()) {
			return true
		}
		if a, err := netip.ParseAddr(w); err == nil && a == addr {
			return true
		}
		if host == w || strings.HasSuffix(host, "."+w) {
			return true
		}
	}
	return false
}
