package admin

import (
	"testing"
	"time"
)

func TestLoginLimitRetainsFailuresAcrossSuccessAndExpires(t *testing.T) {
	s := &server{attempts: make(map[string]attempts)}
	now := time.Unix(100, 0)
	const host = "192.0.2.1"
	for i := 0; i < 4; i++ {
		if _, ok := s.reserveAttempt(host, now); !ok {
			t.Fatal("blocked before fifth attempt")
		}
	}
	window, ok := s.reserveAttempt(host, now)
	if !ok {
		t.Fatal("fifth attempt rejected")
	}
	if _, ok := s.reserveAttempt(host, now); ok {
		t.Fatal("pending attempt did not count")
	}
	s.releaseAttempt(host, window)
	if _, ok := s.reserveAttempt(host, now); !ok {
		t.Fatal("success did not release its own slot")
	}
	if _, ok := s.reserveAttempt(host, window.Add(-time.Nanosecond)); ok {
		t.Fatal("earlier failures were lost")
	}
	if _, ok := s.reserveAttempt("192.0.2.2", now); !ok {
		t.Fatal("unrelated client was limited")
	}
	if _, ok := s.reserveAttempt(host, window); !ok {
		t.Fatal("window did not expire")
	}
}

func TestDelayedLoginCannotReleaseNewWindow(t *testing.T) {
	s := &server{attempts: make(map[string]attempts)}
	const host = "192.0.2.1"
	old, _ := s.reserveAttempt(host, time.Unix(100, 0))
	for i := 0; i < 5; i++ {
		if _, ok := s.reserveAttempt(host, old); !ok {
			t.Fatal("expected a new window")
		}
	}
	s.releaseAttempt(host, old)
	if _, ok := s.reserveAttempt(host, old); ok {
		t.Fatal("late success refunded a newer attempt")
	}
}

func TestSuccessfulLoginReleasesAddress(t *testing.T) {
	s := &server{attempts: make(map[string]attempts)}
	const host = "192.0.2.1"
	window, _ := s.reserveAttempt(host, time.Unix(100, 0))
	s.releaseAttempt(host, window)
	if len(s.attempts) != 0 {
		t.Fatal("empty address entry was retained")
	}
}
