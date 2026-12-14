package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestPreviewAndLiveReminders(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 11, 12, 0, 45, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "reminders.db")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	w := &wakeBot{cfg: config{token: "1:test", allowed: map[int64]bool{42: true}, zone: time.UTC}, db: db, now: func() time.Time { return now }}
	t.Cleanup(func() { w.db.Close() })

	type request struct {
		Text   string
		Markup models.InlineKeyboardMarkup
		ID     int
	}
	requests := make(chan request, 32)
	var seq atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if err := req.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			res.WriteHeader(http.StatusBadRequest)
			return
		}
		call := request{Text: req.FormValue("text")}
		if markup := req.FormValue("reply_markup"); markup != "" {
			if err := json.Unmarshal([]byte(markup), &call.Markup); err != nil {
				t.Error(err)
				res.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		res.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/bot1:test/sendMessage":
			call.ID = int(seq.Add(1))
			requests <- call
			fmt.Fprintf(res, `{"ok":true,"result":{"message_id":%d}}`, call.ID)
		case "/bot1:test/answerCallbackQuery":
			requests <- call
			fmt.Fprint(res, `{"ok":true,"result":true}`)
		default:
			t.Errorf("unexpected Telegram method %s", req.URL.Path)
			res.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	b, err := bot.New(w.cfg.token, bot.WithServerURL(server.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}

	chat := models.Chat{ID: 42, Type: models.ChatTypePrivate}
	message := func(user int64, cmd, text string) {
		w.command(cmd)(ctx, b, &models.Update{Message: &models.Message{Chat: chat, From: &models.User{ID: user}, Text: text}})
	}
	expect := func(text string) request {
		t.Helper()
		select {
		case r := <-requests:
			if !strings.Contains(r.Text, text) {
				t.Fatalf("got %q, want text containing %q", r.Text, text)
			}
			return r
		default:
			t.Fatalf("no Telegram request for %q", text)
			return request{}
		}
	}
	noMessage := func() {
		t.Helper()
		select {
		case r := <-requests:
			t.Fatalf("unexpected Telegram message %q", r.Text)
		default:
		}
	}
	click := func(r request, button string) {
		t.Helper()
		keys := r.Markup.InlineKeyboard
		if len(keys) != 1 || len(keys[0]) != 1 || keys[0][0].Text != button {
			t.Fatalf("expected %q button, got %+v", button, keys)
		}
		w.callback(ctx, b, &models.Update{CallbackQuery: &models.CallbackQuery{
			ID: "click", From: models.User{ID: chat.ID}, Data: keys[0][0].CallbackData,
			Message: models.MaybeInaccessibleMessage{Message: &models.Message{ID: r.ID, Chat: chat}},
		}})
	}

	message(99, "wake", "/wake")
	noMessage()
	message(42, "test", "/test 13:00")
	expect("Preview only — no reminders scheduled.\nWake: 13:00 (UTC)\nLunch: 14:30")
	var count int
	if err := w.db.QueryRowContext(ctx, `SELECT count(*) FROM reminders`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("preview created reminders: count=%d, err=%v", count, err)
	}
	message(42, "wake", "/wake")
	expect("Wake: 12:00 (UTC)\nLunch: 14:00\nDinner: 20:00\nTomorrow’s wake: 11:30")

	now = atMinute(now, 14*60)
	w.notify(ctx, b)
	firstLunch := expect("Lunch reminder (14:00)")
	if err := w.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	w.db = reopened
	w.notify(ctx, b)
	noMessage()

	now = now.Add(2 * time.Minute)
	click(firstLunch, "Delay 30 min")
	expect("Lunch reminder delayed until 14:32")
	w.notify(ctx, b)
	noMessage()
	now = now.Add(30 * time.Minute)
	w.notify(ctx, b)
	snoozedLunch := expect("Lunch reminder (14:32)")
	click(firstLunch, "Delay 30 min")
	expect("This reminder is no longer active.")
	click(snoozedLunch, "Delay 30 min")
	expect("Lunch reminder delayed until 15:02")

	message(42, "wake", "/wake 08:00")
	expect("Lunch: 12:00 (already passed; no reminder)\nDinner: 18:00\nTomorrow’s wake: 08:00")
	now = atMinute(now, 15*60+2)
	w.notify(ctx, b)
	noMessage()
	now = atMinute(now, 18*60)
	w.notify(ctx, b)
	expect("Dinner reminder (18:00)")

	now = atMinute(nextDay(now), 8*60)
	w.notify(ctx, b)
	wake := expect("Time to wake up (08:00)")
	now = now.Add(time.Hour)
	click(wake, "Woke on time")
	expect("Wake time logged.")
	expect("Wake: 08:00 (UTC)\nLunch: 12:00\nDinner: 18:00\nTomorrow’s wake: 08:00")
	click(wake, "Woke on time")
	expect("This reminder is no longer active.")

	now = atMinute(now, 12*60)
	w.notify(ctx, b)
	lunch := expect("Lunch reminder (12:00)")
	click(lunch, "Delay 30 min")
	expect("Lunch reminder delayed until 12:30")
	message(42, "reset", "/reset")
	expect("All reminders canceled.")
	click(lunch, "Delay 30 min")
	expect("This reminder is no longer active.")
	message(42, "reset", "/reset")
	expect("There are no reminders to reset.")
	now = atMinute(now, 18*60)
	w.notify(ctx, b)
	noMessage()
	now = atMinute(nextDay(now), 8*60)
	w.notify(ctx, b)
	noMessage()

	now = atMinute(now, 11*60+47)
	message(42, "wake", "/wake 11:47")
	expect("Tomorrow’s wake: 11:17")
	now = atMinute(nextDay(now), 8*60)
	message(42, "reset", "/reset")
	expect("All reminders canceled.")
	now = atMinute(now, 11*60+17)
	w.notify(ctx, b)
	noMessage()

	message(42, "wake", "/wake 08:00")
	expect("Wake: 08:00 (UTC)\nLunch: 12:00\nDinner: 18:00\nTomorrow’s wake: 08:00")
}
