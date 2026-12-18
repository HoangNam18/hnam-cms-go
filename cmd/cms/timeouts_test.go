package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeTimeoutFlags(t *testing.T) {
	options := flag.NewFlagSet("serve", flag.ContinueOnError)
	got := registerTimeouts(options)
	defaults := serverTimeouts{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Second}
	if *got != defaults {
		t.Fatalf("defaults = %+v, want %+v", *got, defaults)
	}
	err := options.Parse([]string{
		"-read-header-timeout", "750ms", "-write-timeout", "30s",
		"-idle-timeout", "2m", "-shutdown-timeout", "10s",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := got.validate(); err != nil {
		t.Fatal(err)
	}
	want := serverTimeouts{750 * time.Millisecond, 30 * time.Second, 2 * time.Minute, 10 * time.Second}
	if *got != want {
		t.Errorf("timeouts = %+v, want %+v", *got, want)
	}
}

func TestServeRejectsInvalidTimeoutBeforeStartup(t *testing.T) {
	for _, name := range []string{"-read-header-timeout", "-write-timeout", "-idle-timeout", "-shutdown-timeout"} {
		for _, value := range []string{"0", "-1ms", "invalid"} {
			t.Run(name+"="+value, func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "cms.db")
				err := run(t.Context(), []string{"-db", db, "serve", "-addr", "invalid", name, value})
				if err == nil || !strings.Contains(err.Error(), name) {
					t.Fatalf("expected a %s error, got %v", name, err)
				}
				if value != "invalid" && !strings.Contains(err.Error(), "must be positive") {
					t.Errorf("unexpected error: %v", err)
				}
				if _, err := os.Stat(db); !os.IsNotExist(err) {
					t.Fatalf("invalid timeout should not open the database: %v", err)
				}
			})
		}
	}
}
