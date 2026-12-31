package store

import (
	"context"
	"log/slog"
	"strings"
	"testing"
)

// Fix round 28 (no dead fields; owner, 2026-12-08: "failure technical details should go"): the removed-pictures list
// keeps no detail column, so why an outside picture couldn't be copied is written to HOPS's log when it happens, once
// for each picture, with its address and the fetch's own words.
func TestOutsideCopyFailure_IsLoggedOnceWhenItHappens(t *testing.T) {
	var logs strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	old := openTest(t)
	f := &fakeFetch{}
	addrs := OutsideAddresses{Icons: []string{"https://example.com/fail.png"}}
	copies, err := CopyOutsideOnce(context.Background(), old, t.TempDir(), addrs, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = copies.Close() })
	if why := copies.why("icons", "https://example.com/fail.png"); why.Reason != "site-error" {
		t.Fatalf("why = %+v", why)
	}
	out := logs.String()
	if n := strings.Count(out, "https://example.com/fail.png"); n != 1 {
		t.Fatalf("the failure is logged %d times, want once:\n%s", n, out)
	}
	if !strings.Contains(out, "site-error") || !strings.Contains(out, "404") {
		t.Errorf("the log line hasn't the cause:\n%s", out)
	}
}

// Task 9.13s, R13s-3: a picture HOPS has no answer about is listed as one whose reason the log has, so the log has it,
// once however often it is asked for.
func TestAPictureHOPSDidntTryIsLoggedOnce(t *testing.T) {
	var logs strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	o := &OutsideCopies{got: map[string]*outsideCopy{}, failed: map[string]outsideFail{}}
	for range 2 {
		if f := o.why("icons", "https://pictures.example.com/a.png"); f.Reason != removalOther {
			t.Fatalf("why = %+v", f)
		}
	}
	if n := strings.Count(logs.String(), "HOPS didn't try to copy it"); n != 1 {
		t.Errorf("logged %d times, want once: %s", n, logs.String())
	}
}
