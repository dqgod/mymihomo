package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewaySSOIsOptional(t *testing.T) {
	t.Setenv("SSO_LAN_HTTP_IP", "")
	t.Setenv("SSO_ISSUER", "")
	standalone := testGateway(t)
	rec := httptest.NewRecorder()
	standalone.ServeHTTP(rec, httptest.NewRequest("GET", "/login", nil))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "/sso/login") {
		t.Fatal("standalone login offered SSO")
	}
	for _, path := range []string{"/sso/login", "/sso/callback"} {
		rec = httptest.NewRecorder()
		standalone.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatal("disabled SSO route")
		}
	}
	loginCookie(t, standalone)

	issuer := httptest.NewServer(http.NotFoundHandler())
	defer issuer.Close()
	t.Setenv("SSO_ISSUER", issuer.URL)
	t.Setenv("SSO_CLIENT_ID", "panel")
	t.Setenv("SSO_CLIENT_SECRET", "test-secret")
	t.Setenv("SSO_SUBJECT", "owner")
	t.Setenv("SSO_REDIRECT_URI", "https://example.test/sso/callback")
	g := testGateway(t)
	rec = httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest("GET", "https://example.test/login", nil))
	if !strings.Contains(rec.Body.String(), "/sso/login") || strings.Contains(rec.Body.String(), "test-secret") {
		t.Fatal("wrong OIDC login page")
	}
	rec = httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest("GET", "https://elsewhere.test/login", nil))
	if strings.Contains(rec.Body.String(), "/sso/login") {
		t.Fatal("wrong host offered SSO")
	}
	for _, path := range []string{"/sso/login", "/sso/callback?code=test&state=test"} {
		rec = httptest.NewRecorder()
		g.ServeHTTP(rec, httptest.NewRequest("GET", "https://example.test"+path, nil))
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?sso_error=1" || len(g.sessions) != 0 {
			t.Fatal("failed SSO did not return safely to password login")
		}
	}
	// Provider downtime must not prevent local sign-in or opening the SSO link
	// with an already valid local session.
	cookie := loginCookie(t, g)
	if !cookie.Secure {
		t.Fatal("callback host session missing Secure")
	}
	req := httptest.NewRequest("GET", "https://example.test/sso/login", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ui/zashboard/" {
		t.Fatal("existing session required another login")
	}
}
