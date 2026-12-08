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
	date, err := s.dateFromRequest(r, loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid date", err.Error())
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
		if eventDate(ev, loc) == date {
			matches = append(matches, ev)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Start.Before(matches[j].Start)
	})

	resp := calendarResponse{
		Date:     date,
		Timezone: loc.String(),
		Events:   make([]eventResponse, 0, len(matches)),
	}
	for _, ev := range matches {
		resp.Events = append(resp.Events, toEventResponse(ev, loc))
	}

	w.Header().Set("Cache-Control", "public, max-age=300")
	// A valid date always returns 200; an empty list simply means no event
	// that day.
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) location() *time.Location {
	if s.Location != nil {
		return s.Location
	}
	return time.UTC
}

func (s *Server) dateFromRequest(r *http.Request, loc *time.Location) (string, error) {
	if v := r.URL.Query().Get("date"); v != "" {
		return validateDate(v)
	}
	path := strings.Trim(r.URL.Path, "/")
	if path == "" {
		return s.Now().In(loc).Format("2006-01-02"), nil
	}
	return validateDate(path)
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
// ("pas de distribution"…) are deliberately NOT typed "distribution", so they
// are not mistaken for a real distribution downstream.
func eventType(summary string) string {
	s := strings.ToLower(strings.TrimSpace(summary))
	switch {
	case strings.Contains(s, "pas de distribution"):
		return TypeOther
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

type calendarResponse struct {
	Date     string          `json:"date"`
	Timezone string          `json:"timezone"`
	Events   []eventResponse `json:"events"`
}

// all_day flags all-day (VALUE=DATE) events; timed events are always false.
type eventResponse struct {
	UID         string   `json:"uid"`
	Summary     string   `json:"summary"`
	Type        string   `json:"type"`
	Start       string   `json:"start,omitempty"`
	End         string   `json:"end,omitempty"`
	AllDay      bool     `json:"all_day"`
	Description []string `json:"description"`
}

func toEventResponse(ev Event, loc *time.Location) eventResponse {
	resp := eventResponse{
		UID:         ev.UID,
		Summary:     ev.Summary,
		Type:        eventType(ev.Summary),
		AllDay:      ev.AllDay,
		Description: DescriptionItems(ev.Description),
	}
	if !ev.Start.IsZero() {
		if ev.AllDay {
			resp.Start = ev.Start.In(loc).Format("2006-01-02")
		} else {
			resp.Start = ev.Start.In(loc).Format(time.RFC3339)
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
