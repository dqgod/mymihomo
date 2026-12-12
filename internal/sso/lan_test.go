package sso

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	testIP     = "192.168.1.42"
	testIssuer = "http://id.192-168-1-42.sslip.io/realms/home"
	testPanel  = "http://panel.192-168-1-42.sslip.io"
)

func TestFixedLANOptIn(t *testing.T) {
	for _, tc := range []struct {
		ip, issuer, panel string
		allowed           bool
	}{
		{"", testIssuer, testPanel, false},
		{testIP, testIssuer, testPanel, true},
		{"10.2.0.5", "http://10.2.0.5:9000", "http://panel.10-2-0-5.sslip.io:9097", true},
		{"172.16.0.1", "http://id.172-16-0-1.sslip.io", "http://172.16.0.1", true},
		{"8.8.8.8", "http://8.8.8.8", "http://8.8.8.8", false},
		{"172.32.0.1", "http://172.32.0.1", "http://172.32.0.1", false},
		{"169.254.0.1", "http://169.254.0.1", "http://169.254.0.1", false},
		{"::ffff:192.168.1.42", testIssuer, testPanel, false},
		{testIP, "http://user@192.168.1.42", testPanel, false},
		{testIP, testIssuer, "http://user:pass@192.168.1.42", false},
		{testIP, "http://id.192-168-1-43.sslip.io", testPanel, false},
		{testIP, "http://id.example.com", testPanel, false},
		{testIP, testIssuer, testPanel + ".example.org", false},
		{testIP, testIssuer, "http://sub.panel.192-168-1-42.sslip.io", false},
		{testIP, testIssuer, "http://-panel.192-168-1-42.sslip.io", false},
		{testIP, testIssuer, "http://panel.192-168-1-42.sslip.io:65536", false},
		{testIP, testIssuer, "http://127.0.0.1", false},
		{testIP, "https://other.example", testPanel, false},
	} {
		configure(t, tc.issuer)
		t.Setenv("SSO_LAN_HTTP_IP", tc.ip)
		t.Setenv("SSO_REDIRECT_URI", tc.panel+"/sso/callback")
		c := FromEnv("test")
		if (c != nil) != tc.allowed {
			t.Errorf("wrong policy for %q %q %q", tc.ip, tc.issuer, tc.panel)
		}
		if c != nil && (c.Secure() || c.cookie("temp", 60).Secure) {
			t.Error("LAN cookie incorrectly marked secure")
		}
	}
}

type metadataResponse map[string]any

func (m metadataResponse) RoundTrip(*http.Request) (*http.Response, error) {
	data, _ := json.Marshal(m)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data))), Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

func TestLANDiscovery(t *testing.T) {
	configure(t, testIssuer)
	t.Setenv("SSO_LAN_HTTP_IP", testIP)
	t.Setenv("SSO_REDIRECT_URI", testPanel+"/sso/callback")
	c := FromEnv("test")
	transport := c.httpClient.Transport.(*http.Transport)
	if transport.Proxy != nil {
		t.Fatal("client uses environment proxy")
	}
	if _, err := transport.DialContext(context.Background(), "tcp", "id.192-168-1-42.sslip.io:81"); err != errLogin {
		t.Fatal("port is not pinned")
	}
	if _, err := transport.DialContext(context.Background(), "tcp", "arbitrary-host.test:80"); err != errLogin {
		t.Fatal("host is not pinned")
	}
	for _, bad := range []string{"", "authorization_endpoint", "token_endpoint", "jwks_uri", "userinfo_endpoint", "end_session_endpoint"} {
		c := FromEnv("test")
		metadata := metadataResponse{
			"issuer":                 testIssuer,
			"authorization_endpoint": testIssuer + "/auth",
			"token_endpoint":         testIssuer + "/token",
			"jwks_uri":               testIssuer + "/keys",
		}
		if bad != "" {
			metadata[bad] = testPanel + "/wrong-origin"
		}
		c.httpClient.Transport = metadata
		rec := httptest.NewRecorder()
		err := c.Start(rec, httptest.NewRequest("GET", testPanel+"/sso/login", nil))
		if (err == nil) != (bad == "") {
			t.Errorf("invalid discovery result for %q", bad)
		}
		if bad == "" && !strings.HasPrefix(rec.Header().Get("Location"), testIssuer+"/auth?") {
			t.Fatal("missing pinned authorization endpoint")
		}
		if bad != "" && rec.Header().Get("Set-Cookie") != "" {
			t.Fatal("transaction created for invalid issuer metadata")
		}
	}
}
