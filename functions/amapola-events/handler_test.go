package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type testCalendar struct {
	mu     sync.Mutex
	body   string
	status int
	hits   int
}

func (c *testCalendar) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hits++
	if c.status != 0 && c.status != http.StatusOK {
		w.WriteHeader(c.status)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	_, _ = io.WriteString(w, c.body)
}

func (c *testCalendar) setStatus(status int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status = status
}

func (c *testCalendar) hitCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits
}

func newTestServer(t *testing.T, cal *testCalendar) *Server {
	t.Helper()
	ts := httptest.NewServer(cal)
	t.Cleanup(ts.Close)

	s := NewServer()
	s.CalendarURL = ts.URL
	s.Client = ts.Client()
	s.Location = paris(t)
	s.CacheTTL = 5 * time.Minute
	s.Now = func() time.Time {
		return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	}
	return s
}

func readFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/sample.ics")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func doRequest(t *testing.T, s *Server, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	rr := httptest.NewRecorder()
	s.Handle(rr, req)
	return rr
}

func decodeResponse(t *testing.T, rr *httptest.ResponseRecorder) calendarResponse {
	t.Helper()
	var resp calendarResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", rr.Body.String(), err)
	}
	return resp
}

func TestHandleRegularDistribution(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-02")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, removed := range []string{`"cancelled"`, `"double"`} {
		if strings.Contains(body, removed) {
			t.Errorf("response contains removed key %s: %s", removed, body)
		}
	}
	resp := decodeResponse(t, rr)
	if resp.Date != "2026-12-02" {
		t.Errorf("date = %s", resp.Date)
	}
	if len(resp.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(resp.Events))
	}
	ev := resp.Events[0]
	if ev.UID != "regular-1@google.com" {
		t.Errorf("uid = %s", ev.UID)
	}
	if ev.Type != TypeDistribution {
		t.Errorf("type = %q, want %q", ev.Type, TypeDistribution)
	}
	if ev.AllDay {
		t.Error("all_day should be false")
	}
	want := []string{"🥬 paniers légumes", "🥔 pommes de terre", "🍞 pain"}
	if !reflect.DeepEqual(ev.Description, want) {
		t.Errorf("description = %#v, want %#v", ev.Description, want)
	}
}

func TestHandleCancellationTypedOther(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-30")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(resp.Events))
	}
	if got := resp.Events[0].UID; got != "cancel-1@google.com" {
		t.Errorf("uid = %s", got)
	}
	if got := resp.Events[0].Type; got != TypeOther {
		t.Errorf("type = %q, want %q", got, TypeOther)
	}
}

func TestHandlePlainDistribution(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-10")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(resp.Events))
	}
	if got := resp.Events[0].UID; got != "plain-1@google.com" {
		t.Errorf("uid = %s", got)
	}
	if got := resp.Events[0].Type; got != TypeDistribution {
		t.Errorf("type = %q, want %q", got, TypeDistribution)
	}
}

func TestHandleEmptyDate(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-04")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 0 {
		t.Errorf("got %d events, want 0", len(resp.Events))
	}
}

func TestHandleAllDay(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-06-28")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(resp.Events))
	}
	ev := resp.Events[0]
	if ev.UID != "allday-1@google.com" {
		t.Errorf("uid = %s", ev.UID)
	}
	if !ev.AllDay {
		t.Error("all_day should be true")
	}
	if ev.Start != "2026-06-28" {
		t.Errorf("start = %s, want date-only 2026-06-28", ev.Start)
	}
	if got := ev.Type; got != TypeOther {
		t.Errorf("type = %q, want %q", got, TypeOther)
	}
}

func TestHandleAllEventsOrdering(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-13")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)

	var gotUIDs []string
	wantTypes := []string{TypeOther, TypeVisite, TypeAtelier, TypeDistribution}
	for i, ev := range resp.Events {
		gotUIDs = append(gotUIDs, ev.UID)
		if got := ev.Type; got != wantTypes[i] {
			t.Errorf("event %d type = %q, want %q", i, got, wantTypes[i])
		}
	}
	wantUIDs := []string{
		"allday-2@google.com", // all-day sorts first (00:00)
		"multi-visite-1@google.com",
		"multi-atelier-1@google.com",
		"multi-distribution-1@google.com",
	}
	if !reflect.DeepEqual(gotUIDs, wantUIDs) {
		t.Errorf("order = %#v, want %#v", gotUIDs, wantUIDs)
	}
}

func TestHandleAperoPotSingleWord(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-11")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 1 {
		t.Fatalf("got %d events, want 1", len(resp.Events))
	}
	if got := resp.Events[0].Type; got != TypeApero {
		t.Errorf("type = %q, want %q", got, TypeApero)
	}
}

func TestHandleInvalidDate(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	for _, target := range []string{"/?date=2026-02-30", "/?date=nope", "/nope"} {
		rr := doRequest(t, s, http.MethodGet, target)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", target, rr.Code)
		}
	}
	if cal.hitCount() != 0 {
		t.Errorf("calendar was fetched for an invalid date")
	}
}

func TestHandleDefaultDate(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if resp.Date != "2026-12-02" {
		t.Errorf("date = %s, want 2026-12-02", resp.Date)
	}
}

func TestHandlePathDate(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/2026-12-09")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 1 || resp.Events[0].UID != "path-1@google.com" {
		t.Errorf("events = %#v", resp.Events)
	}
}

func TestHandleTimezoneBoundary(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-03")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if len(resp.Events) != 1 || resp.Events[0].UID != "late-1@google.com" {
		t.Errorf("events = %#v", resp.Events)
	}
}

func TestHandleUpstreamError(t *testing.T) {
	cal := &testCalendar{body: readFixture(t), status: http.StatusInternalServerError}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-02")
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
}

func TestHandleCache(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	doRequest(t, s, http.MethodGet, "/?date=2026-12-02")
	doRequest(t, s, http.MethodGet, "/?date=2026-12-02")

	if got := cal.hitCount(); got != 1 {
		t.Errorf("calendar hits = %d, want 1", got)
	}
}

func TestHandleStaleCache(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-02")
	if rr.Code != http.StatusOK {
		t.Fatalf("prime status = %d", rr.Code)
	}

	cal.setStatus(http.StatusInternalServerError)
	s.CacheTTL = 0
	s.Now = func() time.Time {
		return time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC)
	}

	rr = doRequest(t, s, http.MethodGet, "/?date=2026-12-02")
	if rr.Code != http.StatusOK {
		t.Fatalf("stale status = %d, body = %s", rr.Code, rr.Body.String())
	}
}

func TestHandleOptions(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodOptions, "/")
	if rr.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rr.Code)
	}
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("CORS origin = %q", got)
	}
	if cal.hitCount() != 0 {
		t.Errorf("calendar was fetched for OPTIONS")
	}
}

func TestHandleHealth(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/healthz")
	if rr.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rr.Code)
	}
	if cal.hitCount() != 0 {
		t.Errorf("calendar was fetched for health check")
	}
}

func TestHandleMethodNotAllowed(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodPost, "/")
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rr.Code)
	}
}
