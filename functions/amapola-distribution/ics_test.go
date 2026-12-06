package handler

import (
	"os"
	"testing"
	"time"
)

func paris(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatalf("load Europe/Paris: %v", err)
	}
	return loc
}

func TestParseCalendar(t *testing.T) {
	f, err := os.Open("testdata/sample.ics")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	events, err := ParseCalendar(f)
	if err != nil {
		t.Fatalf("ParseCalendar: %v", err)
	}
	if len(events) != 6 {
		t.Fatalf("got %d events, want 6", len(events))
	}

	byUID := make(map[string]Event, len(events))
	for _, ev := range events {
		byUID[ev.UID] = ev
	}

	regular, ok := byUID["regular-1@google.com"]
	if !ok {
		t.Fatal("regular event not found")
	}
	if got := regular.Start.UTC().Format(time.RFC3339); got != "2026-12-02T17:45:00Z" {
		t.Errorf("regular start = %s", got)
	}
	if regular.Description == "" {
		t.Error("regular event has no description")
	}

	if _, ok := byUID["allday-1@google.com"]; ok {
		t.Error("all-day event should be skipped")
	}

	late := byUID["late-1@google.com"]
	if got := late.Start.UTC().Format(time.RFC3339); got != "2026-12-02T23:30:00Z" {
		t.Errorf("late start = %s", got)
	}
}

func TestEventDate(t *testing.T) {
	f, err := os.Open("testdata/sample.ics")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	events, err := ParseCalendar(f)
	if err != nil {
		t.Fatal(err)
	}
	byUID := make(map[string]Event, len(events))
	for _, ev := range events {
		byUID[ev.UID] = ev
	}

	if got := eventDate(byUID["regular-1@google.com"], paris(t)); got != "2026-12-02" {
		t.Errorf("regular date = %s", got)
	}
	if got := eventDate(byUID["late-1@google.com"], paris(t)); got != "2026-12-03" {
		t.Errorf("late date = %s", got)
	}
}
