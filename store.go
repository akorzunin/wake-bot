package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

func openDB(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS reminders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		due INTEGER NOT NULL,
		expires INTEGER NOT NULL,
		message_id INTEGER NOT NULL DEFAULT 0
	)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func replacePlan(ctx context.Context, db *sql.DB, chatID int64, pending []reminder) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM reminders WHERE chat_id = ?`, chatID); err != nil {
		return err
	}
	for _, r := range pending {
		if _, err := tx.ExecContext(ctx, `INSERT INTO reminders (chat_id, kind, due, expires)
			VALUES (?, ?, ?, ?)`, chatID, r.kind, r.due.Unix(), r.expires.Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func resetToday(ctx context.Context, db *sql.DB, chatID int64, now time.Time) (bool, error) {
	// Today's plan always contains a wake reminder for tomorrow; yesterday's plan doesn't.
	tomorrow := nextDay(now)
	end := time.Date(now.Year(), now.Month(), now.Day()+2, 0, 0, 0, 0, now.Location())
	result, err := db.ExecContext(ctx, `DELETE FROM reminders WHERE chat_id = ? AND EXISTS (
		SELECT 1 FROM reminders WHERE chat_id = ? AND kind = ? AND due >= ? AND due < ?
	)`, chatID, chatID, wakeReminder, tomorrow.Unix(), end.Unix())
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func dueReminders(ctx context.Context, db *sql.DB, now time.Time) ([]reminder, error) {
	if _, err := db.ExecContext(ctx, `DELETE FROM reminders WHERE expires <= ?`, now.Unix()); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, chat_id, kind, due FROM reminders
		WHERE message_id = 0 AND due <= ? AND expires > ? ORDER BY due, id`, now.Unix(), now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []reminder
	for rows.Next() {
		var r reminder
		var unix int64
		if err := rows.Scan(&r.id, &r.chatID, &r.kind, &unix); err != nil {
			return nil, err
		}
		r.due = time.Unix(unix, 0).In(now.Location())
		pending = append(pending, r)
	}
	return pending, rows.Err()
}

func reminderForButton(ctx context.Context, db *sql.DB, chatID, id int64, messageID int, now time.Time) (reminder, error) {
	r := reminder{id: id, chatID: chatID}
	var unix int64
	err := db.QueryRowContext(ctx, `SELECT kind, due FROM reminders
		WHERE chat_id = ? AND id = ? AND message_id = ? AND message_id != 0 AND expires > ?`,
		chatID, id, messageID, now.Unix()).Scan(&r.kind, &unix)
	r.due = time.Unix(unix, 0).In(now.Location())
	return r, err
}
