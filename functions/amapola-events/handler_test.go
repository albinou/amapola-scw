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
	for _, removed := range []string{`"cancelled"`, `"double"`, `"connector"`} {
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
	if ev.Title != "🍀 Distribution" {
		t.Errorf("title = %q, want %q", ev.Title, "🍀 Distribution")
	}
	if ev.Canceled {
		t.Error("canceled should be false for a real distribution")
	}
	if ev.DateFR != "mercredi 2 décembre" {
		t.Errorf("date_fr = %q, want %q", ev.DateFR, "mercredi 2 décembre")
	}
	want := []string{"🥬 paniers légumes", "🥔 pommes de terre", "🍞 pain"}
	if !reflect.DeepEqual(ev.Description, want) {
		t.Errorf("description = %#v, want %#v", ev.Description, want)
	}
}

func TestHandleCancellationTypedDistribution(t *testing.T) {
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
	if got := resp.Events[0].Type; got != TypeDistribution {
		t.Errorf("type = %q, want %q", got, TypeDistribution)
	}
	if got := resp.Events[0].Title; got != "⚠️ Pas de distribution" {
		t.Errorf("title = %q, want %q", got, "⚠️ Pas de distribution")
	}
	if !resp.Events[0].Canceled {
		t.Error("canceled should be true for a cancellation")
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
	if ev.DateFR != "dimanche 28 juin" {
		t.Errorf("date_fr = %q, want %q", ev.DateFR, "dimanche 28 juin")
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

func TestHandleRangeQuery(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-12/2026-12-13")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if resp.Date != "" {
		t.Errorf("date = %q, want empty for a range", resp.Date)
	}
	if resp.From != "2026-12-12" || resp.To != "2026-12-13" {
		t.Errorf("from/to = %s/%s, want 2026-12-12/2026-12-13", resp.From, resp.To)
	}

	wantUIDs := []string{
		"am-apero-1@google.com", // 2026-12-12 17:00
		"other-1@google.com",    // 2026-12-12 20:00
		"allday-2@google.com",   // 2026-12-13 00:00 (all-day first)
		"multi-visite-1@google.com",
		"multi-atelier-1@google.com",
		"multi-distribution-1@google.com",
	}
	var gotUIDs []string
	for _, ev := range resp.Events {
		gotUIDs = append(gotUIDs, ev.UID)
	}
	if !reflect.DeepEqual(gotUIDs, wantUIDs) {
		t.Errorf("order = %#v, want %#v", gotUIDs, wantUIDs)
	}
	// Only the response shape differs with a range — types still present.
	if got := resp.Events[0].Type; got != TypeApero {
		t.Errorf("first event type = %q, want %q", got, TypeApero)
	}
	// date_fr is present on each event regardless of the response shape.
	if got := resp.Events[len(resp.Events)-1].DateFR; got != "dimanche 13 décembre" {
		t.Errorf("last event date_fr = %q, want %q", got, "dimanche 13 décembre")
	}
}

func TestHandleRangePath(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/2026-12-02/2026-12-09")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if resp.From != "2026-12-02" || resp.To != "2026-12-09" {
		t.Errorf("from/to = %s/%s", resp.From, resp.To)
	}
	if len(resp.Events) != 3 {
		t.Fatalf("got %d events, want 3 (regular, late, path)", len(resp.Events))
	}
}

func TestHandleReversedRange(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-13/2026-12-02")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", rr.Code, rr.Body.String())
	}
	if cal.hitCount() != 0 {
		t.Errorf("calendar was fetched for a reversed range")
	}
}

func TestHandleEmptyRange(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/?date=2026-12-15/2026-12-20")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if resp.From != "2026-12-15" || resp.To != "2026-12-20" {
		t.Errorf("from/to = %s/%s", resp.From, resp.To)
	}
	if len(resp.Events) != 0 {
		t.Errorf("got %d events, want 0", len(resp.Events))
	}
}

func TestHandleKeywords(t *testing.T) {
	// newTestServer freezes Now at 2026-12-02 12:00 UTC (a Wednesday).
	tests := []struct {
		kw       string
		from     string // "" means single day, then date is asserted via from
		wantUIDs []string
	}{
		// today / tomorrow are single days.
		{"today", "2026-12-02", []string{"regular-1@google.com"}},
		{"tomorrow", "2026-12-03", []string{"late-1@google.com"}},
		// Monday 2026-11-30 .. Sunday 2026-12-06.
		{"this-week", "2026-11-30/2026-12-06", []string{"regular-1@google.com", "late-1@google.com"}},
		// Monday 2026-12-07 .. Sunday 2026-12-13.
		{"next-week", "2026-12-07/2026-12-13", []string{
			"path-1@google.com",
			"plain-1@google.com",
			"apero-pot-1@google.com",
			"am-apero-1@google.com",
			"other-1@google.com",
			"allday-2@google.com",
			"multi-visite-1@google.com",
			"multi-atelier-1@google.com",
			"multi-distribution-1@google.com",
		}},
		// December 2026: 1st .. 31st.
		{"this-month", "2026-12-01/2026-12-31", []string{
			"regular-1@google.com",
			"late-1@google.com",
			"path-1@google.com",
			"plain-1@google.com",
			"apero-pot-1@google.com",
			"am-apero-1@google.com",
			"other-1@google.com",
			"allday-2@google.com",
			"multi-visite-1@google.com",
			"multi-atelier-1@google.com",
			"multi-distribution-1@google.com",
			"other-pote-1@google.com",
			"cancel-1@google.com", // ⚠️ cancellation on 2026-12-30, typed distribution
		}},
	}

	for _, tt := range tests {
		t.Run(tt.kw, func(t *testing.T) {
			cal := &testCalendar{body: readFixture(t)}
			s := newTestServer(t, cal)

			rr := doRequest(t, s, http.MethodGet, "/?date="+tt.kw)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			resp := decodeResponse(t, rr)

			if !strings.Contains(tt.from, "/") {
				// single-day keyword → `date` field
				if resp.Date != tt.from || resp.From != "" {
					t.Errorf("date = %q, from = %q, want %q", resp.Date, resp.From, tt.from)
				}
			} else {
				wantFrom, wantTo, _ := strings.Cut(tt.from, "/")
				if resp.From != wantFrom || resp.To != wantTo || resp.Date != "" {
					t.Errorf("from/to/date = %q/%q/%q, want %q/%q", resp.From, resp.To, resp.Date, wantFrom, wantTo)
				}
			}

			var gotUIDs []string
			for _, ev := range resp.Events {
				gotUIDs = append(gotUIDs, ev.UID)
			}
			if !reflect.DeepEqual(gotUIDs, tt.wantUIDs) {
				t.Errorf("events = %#v, want %#v", gotUIDs, tt.wantUIDs)
			}
		})
	}
}

func TestHandlePathKeyword(t *testing.T) {
	cal := &testCalendar{body: readFixture(t)}
	s := newTestServer(t, cal)

	rr := doRequest(t, s, http.MethodGet, "/this-week")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	resp := decodeResponse(t, rr)
	if resp.From != "2026-11-30" || resp.To != "2026-12-06" {
		t.Errorf("from/to = %s/%s", resp.From, resp.To)
	}
}
