package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memory"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/memorydir"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/secretfiles"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if (len(os.Args) == 2 || len(os.Args) == 3) && os.Args[1] == "memory-budget" {
		commit := ""
		if len(os.Args) == 3 {
			commit = os.Args[2]
		}
		if memoryBudget(ctx, commit) != nil {
			slog.Error("Memory budget check failed")
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 || (len(os.Args) == 3 && os.Args[1] == "memory-kit-pack") {
		switch os.Args[1] {
		case "release-once":
			if releaseOnce(ctx) != nil {
				slog.Error("release not verified; reconcile the approved batch")
				os.Exit(1)
			}
			return
		case "reconcile-parent-acceptances":
			if err := reconcileParents(ctx); err != nil {
				slog.Error("parent acceptance reconciliation rejected")
				os.Exit(1)
			}
			return
		case "memory-kit-pack", "memory-kit-unpack":
			if !kitStorage() {
				os.Exit(1)
			}
			var e error
			if os.Args[1] == "memory-kit-pack" && len(os.Args) == 3 {
				e = memorydir.Pack(ctx, kitDir, os.Args[2], os.Stdout)
			} else if os.Args[1] == "memory-kit-unpack" {
				e = memorydir.Install(ctx, kitDir, os.Stdin)
			} else {
				os.Exit(1)
			}
			if e != nil {
				os.Exit(1)
			}
			return
		case "memory-kit-init", "memory-kit-check":
			if checkKitLibrary(ctx, os.Args[1] == "memory-kit-init") != nil {
				slog.Error("Memory storage unavailable. Check the original volume, permissions and disk space")
				os.Exit(1)
			}
			return
		case "memory-kit-bind", "memory-status", "memory-sync", "memory-rebuild", "memory-local-enable", "memory-local-freeze", "memory-local-rollback":
			if err := memoryAdmin(ctx, os.Args[1]); err != nil {
				slog.Error("Memory operation failed; check memory-status")
				os.Exit(1)
			}
			return
		case "migrate":
			if migrateOwner(ctx) != nil {
				slog.Error("owner migration failed")
				os.Exit(1)
			}
			return
		case "integration-config":
			var owner ownerServer
			report, err := owner.integrationConfig()
			if json.NewEncoder(os.Stdout).Encode(report) != nil || err != nil {
				os.Exit(1)
			}
			return
		case "healthcheck":
			if err := ready(ctx); err != nil {
				if os.Getenv("WUMODE_DOCKER_LOCAL") == "1" {
					slog.Error(localHealthHint(err))
				}
				os.Exit(1)
			}
			return
		}
	}
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || os.Args[1] != "bootstrap-owner" {
			slog.Error("unknown command")
			os.Exit(1)
		}

		if err := bootstrapOwner(ctx); err != nil {
			slog.Error("Owner bootstrap failed", "error", err)
			os.Exit(1)
		}
		return
	}
	addr, err := listenerAddress()
	if err == nil {
		err = run(ctx, addr)
	}
	if err != nil {
		slog.Error("Core stopped", "error", err)
		os.Exit(1)
	}
}

func ownerMode() bool {
	for _, key := range []string{"DATABASE", "ORIGIN", "WORKSPACE", "PROXY", "TAILSCALE_ID", "CERT", "KEY"} {
		if os.Getenv("WUMODE_OWNER_"+key) != "" {
			return true
		}
	}
	return false
}

func run(ctx context.Context, addr string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	if ownerMode() {
		if os.Getenv("WUMODE_CORE_FIXTURE_TOKEN") != "" || os.Getenv("WUMODE_CALENDAR_DATABASE") != "" {
			return errors.New("owner mode cannot serve preview fixtures")
		}
		store, err := ownerStore(ctx)
		if err != nil {
			return err
		}
		defer store.Pool.Close()
		proxy := os.Getenv("WUMODE_OWNER_PROXY")
		owner, err := ownerHandler(store, os.Getenv("WUMODE_OWNER_ORIGIN"), proxy)
		if err != nil {
			return err
		}
		if err := owner.configureMove(os.Getenv("WUMODE_MOVE_NOTICE")); err != nil {
			return err
		}
		if err := owner.installApp("/web/calendar", os.Getenv("WUMODE_OWNER_PROJECT")); err != nil {
			return err
		}
		if _, err = owner.integrationConfig(); err != nil {
			return err
		}
		if owner.localMemory != nil || owner.memoryDir != "" {
			if err := owner.resumeLocalMemory(ctx); err != nil {
				slog.Warn("local Memory reconciliation pending; inspect memory-status before retrying memory-sync")
			}
			watchCtx, stopWatch := context.WithCancel(ctx)
			defer stopWatch()
			go owner.watchLocalMemory(watchCtx)
		}
		if path := os.Getenv("WUMODE_DEVICE_KEYS"); path != "" {
			keys, err := secretfiles.Load(path)
			if err != nil {
				return err
			}
			owner.keys = keys
		}
		if _, e := os.Stat(producerFile); owner.app != nil && e == nil {
			messengerCtx, cancelMessenger := context.WithCancel(ctx)
			defer cancelMessenger()
			go owner.runMessenger(messengerCtx)
			go forwardBoards(messengerCtx)
		}
		if v := os.Getenv("WUMODE_TICKET_SCAN_PROJECT"); v != "" {
			id, err := uuid.Parse(v)
			if err != nil || id == uuid.Nil {
				return errors.New("invalid ticket scan project")
			}
			scanCtx, stop := context.WithCancel(ctx)
			defer stop()
			go owner.followPullTickets(scanCtx, id)
		}
		if v := os.Getenv("WUMODE_SYNC_PROJECT"); v != "" {
			id, err := uuid.Parse(v)
			if err != nil || id == uuid.Nil {
				return errors.New("invalid sync project")
			}
			syncCtx, stop := context.WithCancel(ctx)
			defer stop()
			go owner.followMerges(syncCtx, id)
		}
		cert, key := os.Getenv("WUMODE_OWNER_CERT"), os.Getenv("WUMODE_OWNER_KEY")
		tailID, tailMode := os.LookupEnv("WUMODE_OWNER_TAILSCALE_ID")
		if tailMode && proxy != "" {
			return errors.New("Tailscale requires direct TLS")
		}
		if proxy == "" {
			pair, err := tls.LoadX509KeyPair(cert, key)
			if err != nil {
				return errors.New("owner TLS certificate and key required")
			}
			if os.Getenv("WUMODE_DOCKER_LOCAL") == "1" {
				if err := localCertificate(pair, time.Now()); err != nil {
					return err
				}
			}
			if pair.Leaf != nil {
				owner.certFrom, owner.certUntil = pair.Leaf.NotBefore, pair.Leaf.NotAfter
			}
			if tailMode {
				return owner.serveTailnet(ctx, listener, pair, tailID)
			}
			listener = tls.NewListener(listener, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}})
		} else if cert != "" || key != "" {
			return errors.New("choose direct TLS or one trusted proxy")
		}
		return serve(ctx, listener, owner)
	}
	storage := &memory.Storage{}
	defer storage.Close()
	handler, err := previewHandler(storage, os.Getenv("WUMODE_CORE_FIXTURE_TOKEN"))
	if err != nil {
		return err
	}
	handler, cleanup, err := calendarPreview(ctx, handler)
	if err != nil {
		return err
	}
	defer cleanup()
	return serve(ctx, listener, handler)
}
func serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	slog.Info("Core listening", "address", listener.Addr().String(), "calendar_preview", os.Getenv("WUMODE_CALENDAR_DATABASE") != "")
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
