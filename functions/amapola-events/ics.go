package handler

import (
	"bufio"
	"io"
	"strings"
	"time"
)

// Event is a single VEVENT from the calendar feed.
type Event struct {
	UID         string
	Summary     string
	Description string
	Start       time.Time
	End         time.Time
	AllDay      bool
}

// ParseCalendar parses the iCalendar feed and returns the VEVENTs. Timed
// events use UTC DTSTART/DTEND; all-day events (VALUE=DATE) are parsed as
// midnight UTC and flagged with AllDay. TZID events are still skipped: their
// DTSTART cannot be parsed and they are not among the supported summaries.
func ParseCalendar(r io.Reader) ([]Event, error) {
	lines, err := unfold(r)
	if err != nil {
		return nil, err
	}

	var (
		events  []Event
		current []string
		inEvent bool
	)
	for _, line := range lines {
		switch {
		case strings.EqualFold(line, "BEGIN:VEVENT"):
			inEvent = true
			current = current[:0]
		case strings.EqualFold(line, "END:VEVENT"):
			if inEvent {
				if ev, ok := buildEvent(current); ok {
					events = append(events, ev)
				}
			}
			inEvent = false
			current = nil
		case inEvent && line != "":
			current = append(current, line)
		}
	}
	return events, nil
}

func unfold(r io.Reader) ([]string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var lines []string
	for sc.Scan() {
		line := sc.Text()
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && len(lines) > 0 {
			lines[len(lines)-1] += line[1:]
			continue
		}
		lines = append(lines, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

func buildEvent(lines []string) (Event, bool) {
	var ev Event
	for _, line := range lines {
		name, value, dateValue := parseLine(line)
		switch name {
		case "UID":
			ev.UID = strings.TrimSpace(value)
		case "SUMMARY":
			ev.Summary = unescapeText(value)
		case "DESCRIPTION":
			ev.Description = unescapeText(value)
		case "DTSTART":
			if dateValue {
				t, err := time.Parse("20060102", strings.TrimSpace(value))
				if err != nil {
					return Event{}, false
				}
				ev.Start = t
				ev.AllDay = true
				continue
			}
			t, err := time.Parse("20060102T150405Z", strings.TrimSpace(value))
			if err != nil {
				return Event{}, false
			}
			ev.Start = t
		case "DTEND":
			if dateValue {
				if t, err := time.Parse("20060102", strings.TrimSpace(value)); err == nil {
					ev.End = t
				}
				continue
			}
			if t, err := time.Parse("20060102T150405Z", strings.TrimSpace(value)); err == nil {
				ev.End = t
			}
		}
	}
	if ev.Start.IsZero() {
		return Event{}, false
	}
	return ev, true
}

// parseLine splits a folded ICS line into its property name (with parameters
// stripped), value, and whether the property is a DATE value (VALUE=DATE,
// used by all-day events).
func parseLine(line string) (name, value string, dateValue bool) {
	left, value, ok := strings.Cut(line, ":")
	if !ok {
		return "", "", false
	}
	if i := strings.IndexByte(left, ';'); i >= 0 {
		dateValue = hasDateParam(left[i+1:])
		left = left[:i]
	}
	return strings.ToUpper(strings.TrimSpace(left)), value, dateValue
}

func hasDateParam(params string) bool {
	for _, p := range strings.Split(params, ";") {
		k, v, ok := strings.Cut(p, "=")
		if ok && strings.EqualFold(k, "VALUE") && strings.EqualFold(v, "DATE") {
			return true
		}
	}
	return false
}

func unescapeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n', 'N':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case ',', ';', '\\':
			b.WriteByte(s[i])
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
