package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const helpText = "Use /wake to log the current time, /wake HH:MM to log today’s wake time, /test HH:MM to preview a schedule, or /reset to undo today’s wake entry."
const reminderButtonPrefix = "reminder:"
const telegramTimeout = 5 * time.Second

type wakeBot struct {
	cfg config
	db  *sql.DB
	now func() time.Time

	// Serialize sends with plan changes so an overridden reminder cannot be sent afterward.
	// One slow Telegram send blocks all chats briefly; use per-chat locks if the allowlist grows.
	mu sync.Mutex
}

func (w *wakeBot) safeError(err error) string {
	text := strings.ReplaceAll(err.Error(), w.cfg.token, "[redacted]")
	if w.cfg.proxy != nil && w.cfg.proxy.User != nil {
		text = strings.ReplaceAll(text, w.cfg.proxy.User.String()+"@", "[redacted]@")
	}
	return text
}

func (w *wakeBot) report(operation string, err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("%s: %s", operation, w.safeError(err))
	}
}

func (w *wakeBot) reply(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	ctx, cancel := context.WithTimeout(ctx, telegramTimeout)
	defer cancel()
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text})
	w.report("send reply", err)
}

func (w *wakeBot) command(name string) bot.HandlerFunc {
	return func(ctx context.Context, b *bot.Bot, u *models.Update) {
		m := u.Message
		if m == nil || m.Chat.Type != models.ChatTypePrivate || m.From == nil || !w.cfg.allowed[m.From.ID] {
			return
		}
		if name == "start" || name == "help" {
			w.reply(ctx, b, m.Chat.ID, helpText)
			return
		}
		if name == "reset" {
			if len(strings.Fields(m.Text)) != 1 {
				w.reply(ctx, b, m.Chat.ID, "Usage: /reset")
				return
			}
			w.mu.Lock()
			reset, err := resetToday(ctx, w.db, m.Chat.ID, w.now().In(w.cfg.zone))
			w.mu.Unlock()
			switch {
			case err != nil:
				w.report("reset schedule", err)
				w.reply(ctx, b, m.Chat.ID, "Couldn’t reset your schedule. Please try again.")
			case !reset:
				w.reply(ctx, b, m.Chat.ID, "There’s no wake entry for today to reset.")
			default:
				w.reply(ctx, b, m.Chat.ID, "Today’s wake entry was reset and its reminders canceled. Use /wake to log it again.")
			}
			return
		}
		usage := "Usage: /wake or /wake HH:MM"
		args := strings.Fields(m.Text)[1:]
		preview := name == "test"
		if preview {
			usage = "Usage: /test HH:MM"
		}
		if len(args) > 1 || (preview && len(args) != 1) {
			w.reply(ctx, b, m.Chat.ID, usage)
			return
		}
		var value string
		if len(args) == 1 {
			value = args[0]
		}
		now := w.now().In(w.cfg.zone)
		wake, err := parseWake(value, now)
		if err != nil {
			w.reply(ctx, b, m.Chat.ID, usage)
			return
		}
		if !preview && wake.After(now) {
			w.reply(ctx, b, m.Chat.ID, "Enter a wake time that has already happened today. Use /test to preview a future time.")
			return
		}
		plan := calculate(wake)
		if !preview {
			w.mu.Lock()
			err = replacePlan(ctx, w.db, m.Chat.ID, plan.reminders(now))
			w.mu.Unlock()
			if err != nil {
				w.report("replace schedule", err)
				w.reply(ctx, b, m.Chat.ID, "Couldn’t save your schedule. Please try again.")
				return
			}
		}
		w.reply(ctx, b, m.Chat.ID, plan.summary(preview, now))
	}
}

func (w *wakeBot) callback(ctx context.Context, b *bot.Bot, u *models.Update) {
	q := u.CallbackQuery
	if q == nil || !w.cfg.allowed[q.From.ID] {
		return
	}
	m := q.Message.Message
	if m == nil || m.Chat.Type != models.ChatTypePrivate || m.Chat.ID != q.From.ID {
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(q.Data, reminderButtonPrefix), 10, 64)
	if err != nil {
		return
	}

	w.mu.Lock()
	answer, summary, err := w.applyButton(ctx, m.Chat.ID, id, m.ID)
	w.mu.Unlock()
	if err != nil {
		w.report("update reminder", err)
		answer = "Couldn’t update your reminder. Please try again."
	}
	answerCtx, cancel := context.WithTimeout(ctx, telegramTimeout)
	_, err = b.AnswerCallbackQuery(answerCtx, &bot.AnswerCallbackQueryParams{CallbackQueryID: q.ID, Text: answer})
	cancel()
	w.report("answer reminder button", err)
	if summary != "" {
		w.reply(ctx, b, m.Chat.ID, summary)
	}
}

func (w *wakeBot) applyButton(ctx context.Context, chatID, id int64, messageID int) (answer, summary string, err error) {
	now := w.now().In(w.cfg.zone)
	r, err := reminderForButton(ctx, w.db, chatID, id, messageID, now)
	if errors.Is(err, sql.ErrNoRows) {
		return "This reminder is no longer active.", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if r.kind == wakeReminder {
		plan := calculate(r.due)
		if err := replacePlan(ctx, w.db, chatID, plan.reminders(now)); err != nil {
			return "", "", err
		}
		return "Wake time logged.", plan.summary(false, now), nil
	}
	due := now.Add(30 * time.Minute)
	_, err = w.db.ExecContext(ctx, `UPDATE reminders SET due = ?, expires = ?, message_id = 0 WHERE id = ?`,
		due.Unix(), nextDay(due).Unix(), r.id)
	return fmt.Sprintf("%s reminder delayed until %s.", r.kind, due.Format(clockLayout)), "", err
}

func (w *wakeBot) notify(ctx context.Context, b *bot.Bot) {
	w.mu.Lock()
	defer w.mu.Unlock()
	due, err := dueReminders(ctx, w.db, w.now().In(w.cfg.zone))
	if err != nil {
		w.report("load due reminders", err)
		return
	}
	for _, r := range due {
		if ctx.Err() != nil {
			return
		}
		// In private chats the chat ID is the user ID. Recheck in case the allowlist changed.
		if !w.cfg.allowed[r.chatID] {
			continue
		}
		text, button := fmt.Sprintf("%s reminder (%s).", r.kind, r.due.Format(clockLayout)), "Delay 30 min"
		if r.kind == wakeReminder {
			text, button = fmt.Sprintf("Time to wake up (%s). If you woke at a different time, use /wake or /wake HH:MM.", r.due.Format(clockLayout)), "Woke on time"
		}
		sendCtx, cancel := context.WithTimeout(ctx, telegramTimeout)
		m, err := b.SendMessage(sendCtx, &bot.SendMessageParams{
			ChatID: r.chatID, Text: text,
			ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{
				Text: button, CallbackData: reminderButtonPrefix + strconv.FormatInt(r.id, 10),
			}}}},
		})
		cancel()
		if err != nil {
			w.report("send reminder", err)
			continue
		}
		// At-least-once delivery: Telegram may have accepted the send before a crash or timeout.
		_, err = w.db.ExecContext(ctx, `UPDATE reminders SET message_id = ? WHERE id = ?`, m.ID, r.id)
		w.report("mark reminder sent", err)
	}
}
