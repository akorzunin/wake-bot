package main

import (
	"fmt"
	"strings"
	"time"
)

const clockLayout = "15:04"

type reminderKind string

const (
	lunch        reminderKind = "Lunch"
	dinner       reminderKind = "Dinner"
	wakeReminder reminderKind = "Wake"
)

type reminder struct {
	id, chatID int64
	kind       reminderKind
	due        time.Time
	expires    time.Time
}

func atMinute(day time.Time, minute int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, day.Location())
}

func nextDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, day.Location())
}

func parseWake(value string, now time.Time) (time.Time, error) {
	if value == "" {
		return now.Truncate(time.Minute), nil
	}
	clock, err := time.Parse(clockLayout, value)
	if err != nil {
		return time.Time{}, err
	}
	if clock.Format(clockLayout) == now.Format(clockLayout) {
		return now.Truncate(time.Minute), nil
	}
	wake := atMinute(now, clock.Hour()*60+clock.Minute())
	if wake.Hour() != clock.Hour() || wake.Minute() != clock.Minute() {
		return time.Time{}, fmt.Errorf("wake time does not exist on this date")
	}
	return wake, nil
}

// A zero meal time means there is no useful slot left on the wake date.
type schedule struct {
	wake, lunch, dinner, nextWake time.Time
}

func calculate(wake time.Time) schedule {
	const normalWake = 8 * 60
	wakeMinute := wake.Hour()*60 + wake.Minute()
	delay := max(0, wakeMinute-normalWake)
	meal := func(usual int) time.Time {
		minute := usual + delay/2
		if minute < wakeMinute || minute >= 24*60 {
			return time.Time{}
		}
		return atMinute(wake, minute)
	}
	next := normalWake + max(0, delay-30)
	return schedule{
		wake:     wake,
		lunch:    meal(12 * 60),
		dinner:   meal(18 * 60),
		nextWake: time.Date(wake.Year(), wake.Month(), wake.Day()+1, next/60, next%60, 0, 0, wake.Location()),
	}
}

func (s schedule) reminders(now time.Time) []reminder {
	var pending []reminder
	for _, r := range []reminder{
		{kind: lunch, due: s.lunch},
		{kind: dinner, due: s.dinner},
		{kind: wakeReminder, due: s.nextWake},
	} {
		if !r.due.IsZero() && !r.due.Before(now.Truncate(time.Minute)) {
			r.expires = nextDay(r.due)
			pending = append(pending, r)
		}
	}
	return pending
}

func (s schedule) summary(preview bool, now time.Time) string {
	var text strings.Builder
	if preview {
		text.WriteString("Preview only — no reminders scheduled.\n")
	}
	fmt.Fprintf(&text, "Wake: %s (%s)\n", s.wake.Format(clockLayout), s.wake.Location())
	for _, meal := range []struct {
		kind reminderKind
		due  time.Time
	}{{lunch, s.lunch}, {dinner, s.dinner}} {
		switch {
		case meal.due.IsZero():
			fmt.Fprintf(&text, "%s: skipped (no slot today)\n", meal.kind)
		case !preview && meal.due.Before(now.Truncate(time.Minute)):
			fmt.Fprintf(&text, "%s: %s (already passed; no reminder)\n", meal.kind, meal.due.Format(clockLayout))
		default:
			fmt.Fprintf(&text, "%s: %s\n", meal.kind, meal.due.Format(clockLayout))
		}
	}
	fmt.Fprintf(&text, "Tomorrow’s wake: %s", s.nextWake.Format(clockLayout))
	return text.String()
}
