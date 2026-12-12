package sso

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var singleLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// A LAN exception names one RFC 1918 address, never an arbitrary DNS zone.
func lanHost(host string, ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsPrivate() {
		return false
	}
	if host == ip.String() {
		return true
	}
	label, suffix, found := strings.Cut(strings.ToLower(host), ".")
	return found && singleLabel.MatchString(label) && suffix == strings.ReplaceAll(ip.String(), ".", "-")+".sslip.io"
}

func endpoint(raw string, ip netip.Addr) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "#\\") {
		return nil
	}
	if ip.IsValid() {
		if u.Scheme != "http" || !lanHost(u.Hostname(), ip) {
			return nil
		}
		if u.Host != u.Hostname() {
			port, err := strconv.ParseUint(u.Port(), 10, 16)
			if err != nil || port == 0 || u.Host != net.JoinHostPort(u.Hostname(), strconv.Itoa(int(port))) {
				return nil
			}
		}
		return u
	}
	if u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		return u
	}
	return nil
}

func (c *Client) validEndpoint(raw string) bool {
	u := endpoint(raw, c.lanIP)
	return u != nil && u.Scheme == c.issuer.Scheme &&
		(u.Scheme == "https" || strings.EqualFold(u.Host, c.issuer.Host))
}

func providerClient(issuer *url.URL, ip netip.Addr) *http.Client {
	client := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if !ip.IsValid() {
		return client
	}
	port := issuer.Port()
	if port == "" {
		port = "80"
	}
	// Pin server-to-server requests to the selected address. Keep the issuer's
	// Host header for virtual hosting, without using DNS or environment proxies.
	expected := net.JoinHostPort(issuer.Hostname(), port)
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	client.Transport = &http.Transport{
		IdleConnTimeout: 30 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !strings.EqualFold(addr, expected) {
				return nil, errLogin
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		},
	}
	return client
}
