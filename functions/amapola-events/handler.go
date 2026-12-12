package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

const (
	defaultTimezone = "Europe/Paris"
	defaultCacheTTL = 5 * time.Minute
	fetchTimeout    = 10 * time.Second
	maxFeedBytes    = 8 << 20
)

// Server holds the function configuration and the in-memory calendar cache.
type Server struct {
	CalendarURL string
	Location    *time.Location
	Client      *http.Client
	CacheTTL    time.Duration
	Now         func() time.Time

	mu    sync.Mutex
	cache *cacheEntry
}

type cacheEntry struct {
	events    []Event
	fetchedAt time.Time
}

// NewServer builds a Server from environment variables.
func NewServer() *Server {
	loc, err := time.LoadLocation(envOr("TIMEZONE", defaultTimezone))
	if err != nil {
		log.Printf("invalid TIMEZONE, falling back to %s: %v", defaultTimezone, err)
		loc, err = time.LoadLocation(defaultTimezone)
		if err != nil {
			loc = time.UTC
		}
	}

	ttl := defaultCacheTTL
	if v := os.Getenv("CACHE_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			log.Printf("invalid CACHE_TTL %q, using %s", v, defaultCacheTTL)
		} else {
			ttl = d
		}
	}

	// CalendarURL has no compiled-in default: the deployed function always gets
	// it from the CALENDAR_URL environment variable (set in infra/main.tf).
	// Leaving it unset makes fetch fail loudly, so a missing configuration is
	// visible instead of silently hitting some other feed.
	return &Server{
		CalendarURL: os.Getenv("CALENDAR_URL"),
		Location:    loc,
		Client:      &http.Client{Timeout: fetchTimeout},
		CacheTTL:    ttl,
		Now:         time.Now,
	}
}

var defaultServer = NewServer()

// Handle is the Scaleway Functions entrypoint.
func Handle(w http.ResponseWriter, r *http.Request) {
	defaultServer.Handle(w, r)
}

// Handle serves one HTTP request.
func (s *Server) Handle(w http.ResponseWriter, r *http.Request) {
	setCORS(w)

	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	switch strings.Trim(r.URL.Path, "/") {
	case "health", "healthz":
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}

	loc := s.location()
	per, err := s.periodFromRequest(r, loc)
	if err != nil {
		msg := "invalid date"
		if errors.Is(err, errInvalidPeriod) {
			msg = "invalid period"
		}
		writeError(w, http.StatusBadRequest, msg, err.Error())
		return
	}

	events, err := s.events(r.Context())
	if err != nil {
		log.Printf("calendar fetch failed: %v", err)
		writeError(w, http.StatusBadGateway, "calendar unavailable", "")
		return
	}

	matches := make([]Event, 0, 2)
	for _, ev := range events {
		d := eventDate(ev, loc)
		if d >= per.From && d <= per.To {
			matches = append(matches, ev)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Start.Before(matches[j].Start)
	})

	resp := calendarResponse{
		Timezone: loc.String(),
		Events:   make([]eventResponse, 0, len(matches)),
	}
	if per.single() {
		resp.Date = per.From
	} else {
		resp.From = per.From
		resp.To = per.To
	}
	for _, ev := range matches {
		resp.Events = append(resp.Events, toEventResponse(ev, loc))
	}

	w.Header().Set("Cache-Control", "public, max-age=300")
	// A valid period always returns 200; an empty list simply means no event
	// in that period.
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) location() *time.Location {
	if s.Location != nil {
		return s.Location
	}
	return time.UTC
}

// period is an inclusive date interval, expressed as YYYY-MM-DD strings
// resolved in the server timezone. A single day has From == To.
type period struct {
	From string
	To   string
}

// single reports whether the period covers exactly one day.
func (p period) single() bool { return p.From == p.To }

var errInvalidPeriod = errors.New("expected a date, a date range, or a keyword")

// periodFromRequest resolves the date query parameter (or the path) into a
// period. Accepted forms: a single date, an inclusive date range, or a
// keyword. With no date at all, "today" (in the server timezone) is used.
func (s *Server) periodFromRequest(r *http.Request, loc *time.Location) (period, error) {
	input := r.URL.Query().Get("date")
	if input == "" {
		input = strings.Trim(r.URL.Path, "/")
	}
	if input == "" {
		today, _ := periodForKeyword(s.Now().In(loc), "today")
		return today, nil
	}
	return parsePeriod(input, s.Now().In(loc))
}

func parsePeriod(input string, now time.Time) (period, error) {
	input = strings.TrimSpace(input)
	if from, to, ok := strings.Cut(input, "/"); ok {
		f, err := validateDate(from)
		if err != nil {
			return period{}, err
		}
		t, err := validateDate(to)
		if err != nil {
			return period{}, err
		}
		if f > t {
			return period{}, errors.New("from must be before or equal to to")
		}
		return period{From: f, To: t}, nil
	}
	if d, err := validateDate(input); err == nil {
		return period{From: d, To: d}, nil
	}
	if p, ok := periodForKeyword(now, strings.ToLower(input)); ok {
		return p, nil
	}
	return period{}, errInvalidPeriod
}

func periodForKeyword(now time.Time, kw string) (period, bool) {
	switch kw {
	case "", "today":
		d := now.Format("2006-01-02")
		return period{From: d, To: d}, true
	case "tomorrow":
		d := now.AddDate(0, 0, 1).Format("2006-01-02")
		return period{From: d, To: d}, true
	case "this-week":
		monday := startOfWeek(now)
		return period{monday.Format("2006-01-02"), monday.AddDate(0, 0, 6).Format("2006-01-02")}, true
	case "next-week":
		monday := startOfWeek(now).AddDate(0, 0, 7)
		return period{monday.Format("2006-01-02"), monday.AddDate(0, 0, 6).Format("2006-01-02")}, true
	case "this-month":
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		last := first.AddDate(0, 1, -1)
		return period{first.Format("2006-01-02"), last.Format("2006-01-02")}, true
	}
	return period{}, false
}

// startOfWeek returns the Monday at 00:00 (in now's location) of the week
// containing now. Weeks start on Monday.
func startOfWeek(now time.Time) time.Time {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return day.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
}

func validateDate(v string) (string, error) {
	if len(v) != 10 {
		return "", errors.New("expected YYYY-MM-DD")
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil || t.Format("2006-01-02") != v {
		return "", errors.New("expected YYYY-MM-DD")
	}
	return v, nil
}

func eventDate(ev Event, loc *time.Location) string {
	return ev.Start.In(loc).Format("2006-01-02")
}

// Event types exposed in the API. The type is inferred from the event SUMMARY
// by keyword matching (see eventType).
const (
	TypeDistribution = "distribution"
	TypeApero        = "apéro"
	TypeVisite       = "visite"
	TypeAtelier      = "atelier"
	TypeOther        = "other"
)

var wordBoundaryPot = regexp.MustCompile(`(?i)\bpot\b`)

// eventType infers an event's type from its SUMMARY. Cancellation notices
// ("pas de distribution"…) are typed "distribution" too: downstream they are
// a distribution-class event whose email differs only in its title.
func eventType(summary string) string {
	s := strings.ToLower(strings.TrimSpace(summary))
	switch {
	case strings.Contains(s, "distribution"):
		return TypeDistribution
	case strings.Contains(s, "apéro"):
		return TypeApero
	case strings.Contains(s, "visite"):
		return TypeVisite
	case strings.Contains(s, "atelier"):
		return TypeAtelier
	case wordBoundaryPot.MatchString(s):
		// "Pot AMAPOLA" / "Pot festif" are social apéros; word boundaries keep
		// "Potager" (and "pote") from matching.
		return TypeApero
	default:
		return TypeOther
	}
}

// isCancellation reports whether the event summary is a cancelled-distribution
// notice ("pas de distribution"). Such events are typed "distribution": the
// workflow branches on the canceled field to pick which email to send.
func isCancellation(summary string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(summary)), "pas de distribution")
}

// eventTitle returns the email subject title for a distribution-class event:
// the real one is "🍀 Distribution", a cancellation notice is "⚠️ Pas de
// distribution". The AMAPOLA brand is deliberately NOT part of the title —
// the subject renders it right after: "<title> du|ce <date_fr>".
func eventTitle(summary string) string {
	if isCancellation(summary) {
		return "⚠️ Pas de distribution"
	}
	return "🍀 Distribution"
}

func (s *Server) events(ctx context.Context) ([]Event, error) {
	s.mu.Lock()
	cached := s.cache
	s.mu.Unlock()

	if cached != nil && s.Now().Sub(cached.fetchedAt) < s.CacheTTL {
		return cached.events, nil
	}

	events, err := s.fetch(ctx)
	if err != nil {
		if cached != nil {
			log.Printf("serving stale calendar cache: %v", err)
			return cached.events, nil
		}
		return nil, err
	}

	s.mu.Lock()
	s.cache = &cacheEntry{events: events, fetchedAt: s.Now()}
	s.mu.Unlock()
	return events, nil
}

func (s *Server) fetch(ctx context.Context) ([]Event, error) {
	if s.CalendarURL == "" {
		return nil, errors.New("CALENDAR_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.CalendarURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "amapola-scw/1.0")

	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return nil, fmt.Errorf("calendar returned %s", resp.Status)
	}
	return ParseCalendar(io.LimitReader(resp.Body, maxFeedBytes))
}

// calendarResponse carries either a single-day `date` or an inclusive range
// `from`/`to` (see period), always with the resolved timezone and the events.
type calendarResponse struct {
	Date     string          `json:"date,omitempty"`
	From     string          `json:"from,omitempty"`
	To       string          `json:"to,omitempty"`
	Timezone string          `json:"timezone"`
	Events   []eventResponse `json:"events"`
}

// all_day flags all-day (VALUE=DATE) events; timed events are always false.
// date_fr is the event's local date rendered in French ("mercredi 9
// décembre", "1er" for the 1st). canceled is true for a cancelled
// distribution ("⚠️ Pas de distribution", itself typed "distribution"); title
// is set on distribution-class events only ("🍀 Distribution" or "⚠️ Pas de
// distribution") — the workflow branches on canceled and renders
// "title du|ce date_fr", so the DSL stays a simple field read.
type eventResponse struct {
	UID         string   `json:"uid"`
	Summary     string   `json:"summary"`
	Type        string   `json:"type"`
	Title       string   `json:"title,omitempty"`
	Canceled    bool     `json:"canceled"`
	Start       string   `json:"start,omitempty"`
	End         string   `json:"end,omitempty"`
	AllDay      bool     `json:"all_day"`
	DateFR      string   `json:"date_fr"`
	Description []string `json:"description"`
}

func toEventResponse(ev Event, loc *time.Location) eventResponse {
	resp := eventResponse{
		UID:         ev.UID,
		Summary:     ev.Summary,
		Type:        eventType(ev.Summary),
		AllDay:      ev.AllDay,
		Canceled:    isCancellation(ev.Summary),
		Description: DescriptionItems(ev.Description),
	}
	if resp.Type == TypeDistribution {
		resp.Title = eventTitle(ev.Summary)
	}
	if !ev.Start.IsZero() {
		local := ev.Start.In(loc)
		resp.DateFR = frenchDate(local)
		if ev.AllDay {
			resp.Start = local.Format("2006-01-02")
		} else {
			resp.Start = local.Format(time.RFC3339)
		}
	}
	if !ev.End.IsZero() {
		if ev.AllDay {
			resp.End = ev.End.In(loc).Format("2006-01-02")
		} else {
			resp.End = ev.End.In(loc).Format(time.RFC3339)
		}
	}
	return resp
}

type errorResponse struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg, detail string) {
	writeJSON(w, status, errorResponse{Error: msg, Detail: detail})
}

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
