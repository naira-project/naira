package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Nerzal/gocloak/v13"
	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/httpapi"
	"github.com/naira-project/naira/catalog/internal/pgstore"
	"github.com/naira-project/naira/catalog/internal/pluginmanager"
	"github.com/naira-project/naira/catalog/internal/pluginrun"
	"github.com/naira-project/naira/catalog/internal/scheduling"
)

func main() {
	logger := log.New(os.Stdout, "catalog ", log.LstdFlags)

	config, err := loadConfig()
	if err != nil {
		logger.Fatalf("invalid configuration: %v", err)
	}

	registeredPlugins, cleanup, err := pluginmanager.Register(config.Plugins, config.PluginConnectionTimeout, logger)
	if err != nil {
		logger.Fatalf("failed to register plugins: %v", err)
	}
	defer cleanup()

	keycloakClient := gocloak.NewClient(config.KeycloakBaseURL)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pgPool, err := pgstore.Connect(ctx, config.PostgresURL)
	if err != nil {
		logger.Fatalf("failed to connect to postgres: %v", err)
	}
	defer pgPool.Close()

	graphReader := pgstore.NewGraphReader(pgPool)
	operationStore := pgstore.NewOperations(pgPool)
	snapshotCommitter := pgstore.NewSnapshotCommitter(pgPool)

	interrupted, err := operationStore.MarkInterrupted(ctx)
	if err != nil {
		logger.Fatalf("failed to mark interrupted operations: %v", err)
	}
	if interrupted > 0 {
		logger.Printf("marked %d unfinished operation(s) as interrupted", interrupted)
	}

	runner := pluginrun.NewRunner(ctx, snapshotCommitter.CompleteSnapshotOperation, operationStore, registeredPlugins, config.PluginTimeout, logger)
	scheduler, err := scheduling.NewConfiguredScheduler(config.Plugins, runner.RunPluginAsync, logger)
	if err != nil {
		logger.Fatalf("failed to configure scheduler: %v", err)
	}

	router, err := httpapi.NewRouter(graphReader, runner, config.Plugins, logger, keycloak.Config{
		Client: keycloakClient,
		Realm:  config.KeycloakRealm,
		Issuer: config.KeycloakIssuer,
	})
	if err != nil {
		logger.Fatalf("failed to create router: %v", err)
	}
	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", config.Port),
		Handler:           router,
		ReadHeaderTimeout: config.ReadHeadersTimeout,
	}

	go func() {
		logger.Printf("starting catalog on :%d", config.Port)
		for name, plugin := range config.Plugins {
			logger.Printf("plugin %q -> %s", name, plugin.Address)
		}

		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatalf("server failed: %v", err)
		}
	}()

	<-ctx.Done()
	logger.Println("shutting down catalog service...")

	shutdown(server, scheduler, runner, config.ShutdownTimeout, logger)
	logger.Println("catalog service stopped")
}

func shutdown(
	server *http.Server,
	scheduler *scheduling.Scheduler,
	runner *pluginrun.Runner,
	timeout time.Duration,
	logger *log.Logger,
) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var wg sync.WaitGroup

	wg.Go(func() {
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Printf("error during server shutdown: %v", err)
		}
	})

	wg.Go(func() {
		if err := scheduler.Stop(shutdownCtx); err != nil {
			logger.Printf("error stopping scheduler: %v", err)
		}
	})

	wg.Wait()

	// Wait for any in-flight plugin runs to finish before exiting.
	runner.Wait()
}
