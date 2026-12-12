package handler

import (
	"strconv"
	"time"
)

var (
	// frWeekdays is indexed by time.Weekday (Sunday=0 .. Saturday=6).
	frWeekdays = [...]string{
		"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi",
	}
	// frMonths is indexed by time.Month (1=janvier .. 12=décembre); index 0
	// is left blank so the month number maps directly.
	frMonths = [...]string{
		"", "janvier", "février", "mars", "avril", "mai", "juin",
		"juillet", "août", "septembre", "octobre", "novembre", "décembre",
	}
)

// frenchDate formats a date in French, without the year: "mercredi 9
// décembre". The 1st of a month is "1er" (proper French ordinals), and the
// weekday comes from t itself, so the caller passes a time in the timezone it
// wants the date resolved in.
func frenchDate(t time.Time) string {
	day := strconv.Itoa(t.Day())
	if t.Day() == 1 {
		day = "1er"
	}
	return frWeekdays[t.Weekday()] + " " + day + " " + frMonths[t.Month()]
}
