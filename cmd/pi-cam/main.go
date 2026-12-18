package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/MR-Addict/pi-cam/internal/auth"
	"github.com/MR-Addict/pi-cam/internal/camera"
	"github.com/MR-Addict/pi-cam/internal/config"
	"github.com/MR-Addict/pi-cam/internal/homekit"
	"github.com/MR-Addict/pi-cam/internal/server"
	"github.com/MR-Addict/pi-cam/internal/webui"
)

func main() {
	log.SetFlags(log.LstdFlags)

	if len(os.Args) > 1 && os.Args[1] == "hash-password" {
		if err := runHashPassword(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "hash-password:", err)
			os.Exit(1)
		}
		return
	}

	flags := flag.NewFlagSet("pi-cam", flag.ExitOnError)
	configPath := flags.String("config", "/etc/pi-cam/config.yaml", "path to configuration file")
	_ = flags.Parse(os.Args[1:])

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	users := make(map[string]string, len(cfg.Users))
	for _, user := range cfg.Users {
		users[user.Username] = user.PasswordHash
	}
	authManager := auth.New(users, cfg.SessionTTL.Duration)
	mtxClient := camera.NewClient(cfg.Upstream.API)
	web, err := server.New(cfg, authManager, mtxClient, webui.FS())
	if err != nil {
		log.Fatalf("init server: %v", err)
	}

	httpServer := &http.Server{
		Addr:              cfg.Listen,
		Handler:           web.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	var services sync.WaitGroup
	if cfg.HomeKit.Enabled {
		services.Go(func() {
			if err := homekit.Run(ctx, cfg.Cameras[0], cfg.HomeKit.PIN); err != nil && ctx.Err() == nil {
				log.Printf("HomeKit: %v", err)
			}
		})
	}

	log.Printf("pi-cam listening on %s", cfg.Listen)
	services.Go(func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	})
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
	services.Wait()
}

func runHashPassword(r io.Reader, w io.Writer) error {
	raw, err := io.ReadAll(io.LimitReader(r, 1024))
	if err != nil {
		return err
	}
	password := strings.TrimRight(string(raw), "\r\n")
	if password == "" {
		return errors.New("password must not be empty")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, hash)
	return err
}
