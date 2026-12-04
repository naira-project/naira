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
	"github.com/naira-project/naira/catalog/internal/catalog"
	"github.com/naira-project/naira/catalog/internal/httpapi"
	"github.com/naira-project/naira/catalog/internal/operations"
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

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var (
		reader    catalog.Reader
		runner    interface{ Wait() }
		runAPI    pluginrun.PluginRunner
		scheduler *scheduling.Scheduler
		cleanup   = func() {}
	)

	if config.SnapshotFile != "" {
		reader, err = catalog.ReadSnapshot(config.SnapshotFile)
		if err != nil {
			logger.Fatalf("failed to load catalog snapshot: %v", err)
		}
		logger.Printf("loaded read-only catalog snapshot from %s", config.SnapshotFile)
	} else {
		registeredPlugins, pluginCleanup, registerErr := pluginmanager.Register(config.Plugins, config.PluginConnectionTimeout, logger)
		if registerErr != nil {
			logger.Fatalf("failed to register plugins: %v", registerErr)
		}
		cleanup = pluginCleanup
		store := catalog.NewMemoryStore()
		pluginRunner := pluginrun.NewRunner(ctx, store, operations.NewMemoryStore(), registeredPlugins, config.PluginTimeout, logger)
		runner = pluginRunner
		runAPI = pluginRunner
		scheduler, err = scheduling.NewConfiguredScheduler(config.Plugins, pluginRunner.RunPluginAsync, logger)
		if err != nil {
			logger.Fatalf("failed to configure scheduler: %v", err)
		}
		reader = store
	}
	defer cleanup()

	keycloakClient := gocloak.NewClient(config.KeycloakBaseURL)

	router, err := httpapi.NewRouter(reader, runAPI, config.Plugins, logger, keycloak.Config{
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
	runner interface{ Wait() },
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

	if scheduler != nil {
		wg.Go(func() {
			if err := scheduler.Stop(shutdownCtx); err != nil {
				logger.Printf("error stopping scheduler: %v", err)
			}
		})
	}

	wg.Wait()

	if runner != nil {
		runner.Wait()
	}
}
