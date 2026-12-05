package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"crypto/rand"
	"github.com/gofiber/fiber/v3"
	"golang.org/x/term"
	"ivankhm.com/kuruma-tutor/internal/notify"
	"ivankhm.com/kuruma-tutor/internal/site"
	"ivankhm.com/kuruma-tutor/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(os.Args[1:]); err != nil {
		slog.Error("operation_failed", "reason", err.Error())
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: kuruma [serve|bootstrap|hash-password|secret|telegram-chat]")
	}
	mode := "serve"
	if len(args) == 1 {
		mode = args[0]
	}
	switch mode {
	case "hash-password":
		var password string
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, "Admin password: ")
			data, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return err
			}
			fmt.Fprint(os.Stderr, "Confirm password: ")
			confirm, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return err
			}
			if string(confirm) != string(data) {
				return fmt.Errorf("passwords do not match")
			}
			password = string(data)
		} else {
			scanner := bufio.NewScanner(os.Stdin)
			if !scanner.Scan() {
				return fmt.Errorf("password missing from stdin")
			}
			password = strings.TrimSuffix(scanner.Text(), "\r")
		}
		hash, err := site.HashPassword(password)
		if err != nil {
			return err
		}
		fmt.Println(hash)
		return nil
	case "secret":
		var secret [32]byte
		rand.Read(secret[:])
		fmt.Println(base64.RawURLEncoding.EncodeToString(secret[:]))
		return nil
	case "bootstrap":
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := store.Bootstrap(ctx, os.Getenv("GOOGLE_SPREADSHEET_ID")); err != nil {
			return err
		}
		fmt.Println("Google Sheets schema " + store.Schema + " verified.")
		return nil
	case "telegram-chat":
		token := os.Getenv("TELEGRAM_BOT_TOKEN")
		if !site.ValidTelegramToken(token) {
			return fmt.Errorf("invalid TELEGRAM_BOT_TOKEN")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		id, err := notify.NewTelegram(token, "").Pair(ctx, os.Getenv("TELEGRAM_PAIR_CODE"))
		if err != nil {
			return err
		}
		fmt.Println(id)
		return nil
	case "serve":
		return serve()
	default:
		return fmt.Errorf("unknown command")
	}
}
func serve() error {
	cfg, err := site.ConfigFromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var repo store.Repository
	if cfg.Memory {
		repo = store.NewMemory()
	} else {
		initCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
		repo, err = store.NewSheets(initCtx, cfg.SheetID)
		cancel()
		if err != nil {
			return err
		}
	}
	wake := make(chan struct{}, 1)
	if err := site.CheckBundle(); err != nil {
		return err
	}
	app, err := site.NewApp(cfg, repo, wake)
	if err != nil {
		return err
	}
	var workers sync.WaitGroup
	workers.Go(func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		wasReady := repo.Ready()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				check, cancel := context.WithTimeout(ctx, 12*time.Second)
				repo.Refresh(check)
				cancel()
				if ready := repo.Ready(); ready != wasReady {
					slog.Info("storage_readiness_changed", "ready", ready)
					wasReady = ready
				}
			}
		}
	})
	if cfg.Delivery.Enabled("email_confirmation") || cfg.Delivery.Enabled("telegram_booking") {
		workers.Go(func() { notify.Run(ctx, repo, cfg.Delivery, wake, slog.Default()) })
	}
	serverDone := make(chan error, 1)
	go func() { serverDone <- app.Listen(cfg.Address, fiber.ListenConfig{DisableStartupMessage: true}) }()
	slog.Info("service_started", "address", cfg.Address, "environment", cfg.Environment)
	select {
	case err = <-serverDone:
		stop()
	case <-ctx.Done():
		err = app.ShutdownWithTimeout(30 * time.Second)
	}
	workers.Wait()
	return err
}
