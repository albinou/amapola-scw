package handler

import (
	"errors"
	"testing"
	"time"
)

func testNow() time.Time {
	// Wednesday 2026-12-02, in Paris.
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		panic(err)
	}
	return time.Date(2026, 12, 2, 12, 0, 0, 0, loc)
}

func TestParsePeriodDate(t *testing.T) {
	p, err := parsePeriod(" 2026-12-02 ", testNow())
	if err != nil {
		t.Fatal(err)
	}
	if p.From != "2026-12-02" || p.To != "2026-12-02" || !p.single() {
		t.Errorf("period = %+v, want single 2026-12-02", p)
	}
}

func TestParsePeriodRange(t *testing.T) {
	p, err := parsePeriod("2026-12-02/2026-12-13", testNow())
	if err != nil {
		t.Fatal(err)
	}
	if p.From != "2026-12-02" || p.To != "2026-12-13" || p.single() {
		t.Errorf("period = %+v, want 2026-12-02..2026-12-13", p)
	}

	if _, err := parsePeriod("2026-12-13/2026-12-02", testNow()); err == nil {
		t.Error("reversed range should be rejected")
	}
	if _, err := parsePeriod("2026-12-02/nope", testNow()); err == nil {
		t.Error("invalid range bound should be rejected")
	}
}

func TestParsePeriodKeyword(t *testing.T) {
	tests := []struct {
		kw   string
		from string
		to   string
	}{
		{"today", "2026-12-02", "2026-12-02"},
		{"tomorrow", "2026-12-03", "2026-12-03"},
		{"this-week", "2026-11-30", "2026-12-06"},
		{"next-week", "2026-12-07", "2026-12-13"},
		{"this-month", "2026-12-01", "2026-12-31"},
	}
	for _, tt := range tests {
		t.Run(tt.kw, func(t *testing.T) {
			p, err := parsePeriod(tt.kw, testNow())
			if err != nil {
				t.Fatal(err)
			}
			if p.From != tt.from || p.To != tt.to {
				t.Errorf("%s = %s..%s, want %s..%s", tt.kw, p.From, p.To, tt.from, tt.to)
			}
		})
	}
}

func TestParsePeriodInvalid(t *testing.T) {
	for _, in := range []string{"nope", "last-week", "2026-13-01", "2026-12-01T00:00:00"} {
		if _, err := parsePeriod(in, testNow()); err == nil {
			t.Errorf("parsePeriod(%q) should fail", in)
		} else if !errors.Is(err, errInvalidPeriod) {
			// date-format errors like 2026-13-01 are "expected YYYY-MM-DD".
			t.Logf("parsePeriod(%q) = %v", in, err)
		}
	}
	if _, err := parsePeriod("nope", testNow()); !errors.Is(err, errInvalidPeriod) {
		t.Errorf("unknown keyword should return errInvalidPeriod, got %v", err)
	}
}

func TestStartOfWeekMonday(t *testing.T) {
	loc := testNow().Location()
	if got := startOfWeek(testNow()); got.Format("2006-01-02") != "2026-11-30" {
		t.Errorf("startOfWeek(2026-12-02) = %s, want 2026-11-30 (Monday)", got.Format("2006-01-02"))
	}

	// A Monday is its own week start.
	monday := time.Date(2026, 11, 30, 0, 0, 0, 0, loc)
	if got := startOfWeek(monday); got != monday {
		t.Errorf("startOfWeek(Monday) = %v, want itself", got)
	}

	// A Sunday belongs to the previous Monday's week.
	sunday := time.Date(2026, 12, 6, 23, 59, 0, 0, loc)
	if got := startOfWeek(sunday).Format("2006-01-02"); got != "2026-11-30" {
		t.Errorf("startOfWeek(Sunday) = %s, want 2026-11-30", got)
	}
}

func TestThisMonthEdge(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	// February in a non-leap year: 2026-02-10 → 2026-02-01..2026-02-28.
	feb := time.Date(2026, 2, 10, 12, 0, 0, 0, loc)
	p, ok := periodForKeyword(feb, "this-month")
	if !ok {
		t.Fatal("this-month not recognized")
	}
	if p.From != "2026-02-01" || p.To != "2026-02-28" {
		t.Errorf("february this-month = %s..%s, want 2026-02-01..2026-02-28", p.From, p.To)
	}

	// Leap February: 2024-02-10 → 2024-02-01..2024-02-29.
	leap := time.Date(2024, 2, 10, 12, 0, 0, 0, loc)
	p, _ = periodForKeyword(leap, "this-month")
	if p.To != "2024-02-29" {
		t.Errorf("leap february end = %s, want 2024-02-29", p.To)
	}
}
