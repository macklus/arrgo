package web

import (
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLoginLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if b, _ := l.Blocked("1.2.3.4"); b {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("1.2.3.4")
	}
	if b, wait := l.Blocked("1.2.3.4"); !b || wait != time.Minute {
		t.Fatalf("should be blocked for a minute, got %v %v", b, wait)
	}
	if b, _ := l.Blocked("5.6.7.8"); b {
		t.Fatal("other IPs are not affected")
	}
	now = now.Add(61 * time.Second)
	if b, _ := l.Blocked("1.2.3.4"); b {
		t.Fatal("the window has passed")
	}
	l.Fail("1.2.3.4")
	l.Reset("1.2.3.4")
	if len(l.fails) != 0 {
		t.Fatal("reset should forget the IP")
	}
}
