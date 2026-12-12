package handler

import (
	"testing"
	"time"
)

func TestFrenchDate(t *testing.T) {
	paris := paris(t)
	tests := []struct {
		name string
		t    time.Time
		want string
	}{
		{"regular distribution", time.Date(2026, 12, 2, 18, 45, 0, 0, paris), "mercredi 2 décembre"},
		{"path distribution", time.Date(2026, 12, 9, 18, 45, 0, 0, paris), "mercredi 9 décembre"},
		{"plain distribution", time.Date(2026, 12, 10, 0, 0, 0, 0, paris), "jeudi 10 décembre"},
		{"apéro pot", time.Date(2026, 12, 11, 19, 0, 0, 0, paris), "vendredi 11 décembre"},
		{"weekend", time.Date(2026, 12, 13, 10, 0, 0, 0, paris), "dimanche 13 décembre"},
		{"monday week start", time.Date(2026, 11, 30, 0, 0, 0, 0, paris), "lundi 30 novembre"},
		{"all-day june", time.Date(2026, 6, 28, 0, 0, 0, 0, paris), "dimanche 28 juin"},
		{"first of month", time.Date(2026, 1, 1, 0, 0, 0, 0, paris), "jeudi 1er janvier"},
		{"leap day", time.Date(2024, 2, 29, 0, 0, 0, 0, paris), "jeudi 29 février"},
		{"century non-leap", time.Date(2100, 2, 28, 0, 0, 0, 0, paris), "dimanche 28 février"},
		{"leap century", time.Date(2000, 2, 29, 0, 0, 0, 0, paris), "mardi 29 février"},
		{"new year's eve", time.Date(2026, 12, 31, 0, 0, 0, 0, paris), "jeudi 31 décembre"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := frenchDate(tt.t); got != tt.want {
				t.Errorf("frenchDate(%s) = %q, want %q", tt.t.Format("2006-01-02"), got, tt.want)
			}
		})
	}
}
