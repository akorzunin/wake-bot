package main

import (
	"testing"
	"time"
)

func TestCalculate(t *testing.T) {
	for _, tc := range []struct{ wake, lunch, dinner, next string }{
		{"07:00", "12:00", "18:00", "08:00"},
		{"08:20", "12:10", "18:10", "08:00"},
		{"12:00", "14:00", "20:00", "11:30"},
		{"12:01", "14:00", "20:00", "11:31"},
		{"17:00", "", "22:30", "16:30"},
		{"21:00", "", "", "20:30"},
	} {
		t.Run(tc.wake, func(t *testing.T) {
			wake, err := parseWake(tc.wake, time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			s := calculate(wake)
			for _, slot := range []struct {
				got  time.Time
				want string
			}{{s.lunch, tc.lunch}, {s.dinner, tc.dinner}, {s.nextWake, tc.next}} {
				if slot.want == "" {
					if !slot.got.IsZero() {
						t.Errorf("wanted skipped slot, got %s", slot.got)
					}
				} else if slot.got.Format(clockLayout) != slot.want {
					t.Errorf("got %s, want %s", slot.got.Format(clockLayout), slot.want)
				}
			}
			if s.nextWake.Format(time.DateOnly) != "2027-01-01" {
				t.Errorf("next wake is not tomorrow: %s", s.nextWake)
			}
		})
	}
}

func TestScheduleAcrossDST(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := calculate(time.Date(2026, 3, 28, 12, 0, 0, 0, zone))
	if got := s.nextWake.Format(time.RFC3339); got != "2026-03-29T11:30:00+02:00" {
		t.Fatalf("next wake after clock change = %s", got)
	}
	if _, err := parseWake("02:30", s.nextWake); err == nil {
		t.Fatal("accepted a nonexistent wall-clock time")
	}
}
