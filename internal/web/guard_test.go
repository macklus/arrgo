package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHostAllowed(t *testing.T) {
	s := &Server{allowedHosts: allowedHostList("https://arrgo.example.org/", []string{"media.example.net"})}
	for host, want := range map[string]bool{
		"192.168.1.10:7879": true, "[::1]:7879": true, "localhost:7879": true, "nas:7879": true,
		"nas.local": true, "arrgo.lan": true, "box.home.arpa": true, "arrgo.example.org": true,
		"media.example.net:443": true, "evil.example": false, "rebind.attacker.com:7879": false,
	} {
		if got := s.hostAllowed(host); got != want {
			t.Errorf("hostAllowed(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestIPExtractorTrustsOnlyConfiguredProxies(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.168.1.20:5555"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if ip := ipExtractor(nil)(req); ip != "192.168.1.20" {
		t.Fatalf("no proxies: %s", ip)
	}
	if ip := ipExtractor([]string{"10.0.0.0/8"})(req); ip != "192.168.1.20" {
		t.Fatalf("untrusted peer: %s", ip)
	}
	if ip := ipExtractor([]string{"192.168.1.20"})(req); ip != "1.2.3.4" {
		t.Fatalf("trusted proxy: %s", ip)
	}
}

func TestLimiterAttemptCountsBeforeCheck(t *testing.T) {
	l := NewLoginLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if blocked, _ := l.Attempt("1.1.1.1"); blocked {
			t.Fatalf("blocked at attempt %d", i+1)
		}
	}
	if blocked, _ := l.Attempt("1.1.1.1"); !blocked {
		t.Fatal("fourth attempt not blocked")
	}
	l.Reset("1.1.1.1")
	if blocked, _ := l.Attempt("1.1.1.1"); blocked {
		t.Fatal("blocked after reset")
	}
}

func TestLocalIP(t *testing.T) {
	for ip, want := range map[string]bool{"127.0.0.1": true, "10.1.2.3": true, "192.168.0.5": true, "fe80::1": true, "8.8.8.8": false, "": false} {
		if localIP(ip) != want {
			t.Errorf("localIP(%q) != %v", ip, want)
		}
	}
}
