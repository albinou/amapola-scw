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

func parseFixture(t *testing.T) ([]Event, map[string]Event) {
	t.Helper()
	f, err := os.Open("testdata/sample.ics")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	events, err := ParseCalendar(f)
	if err != nil {
		t.Fatalf("ParseCalendar: %v", err)
	}
	byUID := make(map[string]Event, len(events))
	for _, ev := range events {
		byUID[ev.UID] = ev
	}
	return events, byUID
}

func TestParseCalendar(t *testing.T) {
	events, byUID := parseFixture(t)
	if len(events) != 15 {
		t.Fatalf("got %d events, want 15", len(events))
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
	if regular.AllDay {
		t.Error("regular event should not be all-day")
	}

	late := byUID["late-1@google.com"]
	if got := late.Start.UTC().Format(time.RFC3339); got != "2026-12-02T23:30:00Z" {
		t.Errorf("late start = %s", got)
	}
}

func TestParseAllDay(t *testing.T) {
	_, byUID := parseFixture(t)

	allday, ok := byUID["allday-1@google.com"]
	if !ok {
		t.Fatal("all-day event not found")
	}
	if !allday.AllDay {
		t.Error("all-day event should be flagged AllDay")
	}
	if got := allday.Start.UTC().Format("2006-01-02"); got != "2026-06-28" {
		t.Errorf("all-day start = %s, want 2026-06-28", got)
	}
	if got := allday.End.UTC().Format("2006-01-02"); got != "2026-06-29" {
		t.Errorf("all-day end = %s, want 2026-06-29", got)
	}
}

func TestEventDate(t *testing.T) {
	_, byUID := parseFixture(t)

	if got := eventDate(byUID["regular-1@google.com"], paris(t)); got != "2026-12-02" {
		t.Errorf("regular date = %s", got)
	}
	if got := eventDate(byUID["late-1@google.com"], paris(t)); got != "2026-12-03" {
		t.Errorf("late date = %s", got)
	}
	if got := eventDate(byUID["allday-1@google.com"], paris(t)); got != "2026-06-28" {
		t.Errorf("all-day date = %s", got)
	}
}
