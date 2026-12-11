package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := readConfig(".env")
	if err != nil {
		return err
	}
	db, err := openDB(cfg.dbPath)
	if err != nil {
		return fmt.Errorf("open reminder database: %w", err)
	}
	defer db.Close()
	w := &wakeBot{cfg: cfg, db: db, now: time.Now}
	const pollTimeout = 30 * time.Second
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	if cfg.proxy != nil {
		transport.Proxy = http.ProxyURL(cfg.proxy)
	}
	b, err := bot.New(cfg.token,
		bot.WithHTTPClient(pollTimeout, &http.Client{Transport: transport, Timeout: pollTimeout + telegramTimeout}),
		bot.WithNotAsyncHandlers(),
		bot.WithAllowedUpdates(bot.AllowedUpdates{"message", "callback_query"}),
		bot.WithDefaultHandler(func(context.Context, *bot.Bot, *models.Update) {}),
		bot.WithErrorsHandler(func(err error) { w.report("telegram polling", err) }),
		bot.WithCheckInitTimeout(telegramTimeout),
	)
	if err != nil {
		return fmt.Errorf("initialize Telegram client: %s", w.safeError(err))
	}
	for _, name := range []string{"start", "help", "wake", "test", "reset"} {
		b.RegisterHandler(bot.HandlerTypeMessageText, name, bot.MatchTypeCommandStartOnly, w.command(name))
	}
	b.RegisterHandler(bot.HandlerTypeCallbackQueryData, reminderButtonPrefix, bot.MatchTypePrefix, w.callback)

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		w.notify(ctx, b)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.notify(ctx, b)
			}
		}
	}()
	log.Printf("Wake Bot is polling (time zone: %s)", cfg.zone)
	b.Start(ctx)
	stoppedUnexpectedly := ctx.Err() == nil
	stop()
	<-done
	if stoppedUnexpectedly {
		return fmt.Errorf("Telegram polling stopped unexpectedly")
	}
	return nil
}
