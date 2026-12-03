package main

import (
	"context"
	"crypto/sha1"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
)

// fakeSonicWall serves the login and session endpoints. known says whether
// the server still accepts the swap cookie it handed out.
type fakeSonicWall struct {
	srv     *httptest.Server
	logins  atomic.Int32
	logouts atomic.Int32
	known   atomic.Bool
}

func newFakeSonicWall(t *testing.T) (*fakeSonicWall, *NXSession) {
	t.Helper()
	f := &fakeSonicWall{}
	mux := http.NewServeMux()
	mux.HandleFunc("/cgi-bin/userLogin", func(w http.ResponseWriter, r *http.Request) {
		f.logins.Add(1)
		f.known.Store(true)
		http.SetCookie(w, &http.Cookie{Name: "swap", Value: "cookie", Path: "/"})
	})
	mux.HandleFunc("/cgi-bin/userLogout", func(w http.ResponseWriter, r *http.Request) {
		f.logouts.Add(1)
		f.known.Store(false)
	})
	mux.HandleFunc("/cgi-bin/sslvpnclient", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("swap"); err != nil || c.Value != "cookie" || !f.known.Load() {
			fmt.Fprintln(w, "<html><body>please log in</body></html>")
			return
		}
		fmt.Fprintln(w, "<html>\nSessionId = abc\nNX_TUNNEL_PROTO_VER = 2.0\nRoute = 10.0.0.0/255.0.0.0\n</html>")
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)

	host, portStr, _ := net.SplitHostPort(f.srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	sum := sha1.Sum(f.srv.Certificate().Raw)
	cfg := &Config{
		Server: host, Port: port, Username: "u", Password: "p",
		Fingerprint: formatFingerprint(sum[:]), DNSBackend: "none",
	}
	s := NewNXSession(cfg, nil, nil)
	s.ctx = context.Background()
	if err := s.setup(); err != nil {
		t.Fatal(err)
	}
	return f, s
}

func TestEstablishResumesLogin(t *testing.T) {
	f, s := newFakeSonicWall(t)

	if resumed, err := s.establish(); err != nil || resumed {
		t.Fatalf("first establish: resumed=%v err=%v", resumed, err)
	}
	if resumed, err := s.establish(); err != nil || !resumed {
		t.Fatalf("second establish: resumed=%v err=%v, want a resume", resumed, err)
	}
	if n := f.logins.Load(); n != 1 {
		t.Errorf("%d logins, want 1 (a reconnect must not log in again)", n)
	}
	if s.srvOptions["SessionId"] != "abc" || len(s.routes) != 1 {
		t.Errorf("options not refreshed: %v %v", s.srvOptions, s.routes)
	}
}

func TestEstablishLogsInAgainWhenSessionExpired(t *testing.T) {
	f, s := newFakeSonicWall(t)

	if _, err := s.establish(); err != nil {
		t.Fatal(err)
	}
	f.known.Store(false) // server-side timeout
	resumed, err := s.establish()
	if err != nil || resumed {
		t.Fatalf("establish after expiry: resumed=%v err=%v", resumed, err)
	}
	if n := f.logins.Load(); n != 2 {
		t.Errorf("%d logins, want 2", n)
	}
	if s.srvOptions["SessionId"] != "abc" {
		t.Errorf("no session after re-login: %v", s.srvOptions)
	}
}

func TestEstablishKeepsLoginWhenServerUnreachable(t *testing.T) {
	f, s := newFakeSonicWall(t)

	if _, err := s.establish(); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()
	if _, err := s.establish(); err == nil {
		t.Fatal("establish against a closed server should fail")
	}
	if !s.loggedIn {
		t.Error("a network error must not throw the login away")
	}
}

func TestCloseLogsOut(t *testing.T) {
	f, s := newFakeSonicWall(t)

	if _, err := s.establish(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s.Close()
	if n := f.logouts.Load(); n != 1 {
		t.Errorf("%d logouts, want 1", n)
	}
}
