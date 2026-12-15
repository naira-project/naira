package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/naira-project/naira/catalog/internal/auth/keycloak"
	"github.com/naira-project/naira/catalog/internal/authz"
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

	registeredPlugins, cleanup, err := pluginmanager.Register(config.Plugins, config.PluginConnectionTimeout, logger)
	if err != nil {
		logger.Fatalf("failed to register plugins: %v", err)
	}
	defer cleanup()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store := catalog.NewMemoryStore()
	runner := pluginrun.NewRunner(ctx, store, operations.NewMemoryStore(), registeredPlugins, config.PluginTimeout, logger)
	scheduler, err := scheduling.NewConfiguredScheduler(config.Plugins, runner.RunPluginAsync, logger)
	if err != nil {
		logger.Fatalf("failed to configure scheduler: %v", err)
	}

	verifier, err := keycloak.NewOIDCVerifier(ctx, keycloak.OIDCConfig{
		JWKSURL:         config.KeycloakBaseURL + "/realms/" + url.PathEscape(config.KeycloakRealm) + "/protocol/openid-connect/certs",
		Issuer:          config.KeycloakIssuer,
		BrowserAudience: config.OIDCBrowserAudience,
		APIAudience:     config.OIDCAPIAudience,
	})
	if err != nil {
		logger.Fatalf("failed to create token verifier: %v", err)
	}
	authorizer, err := newAuthorizer(ctx, config, logger)
	if err != nil {
		logger.Fatalf("failed to set up authorization: %v", err)
	}

	router, err := httpapi.NewRouter(store, runner, config.Plugins, logger, keycloak.Config{Verifier: verifier}, authorizer)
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

// newAuthorizer bootstraps OpenFGA, retrying for up to a minute, or returns
// authz.AllowAll when OpenFGA is not configured.
func newAuthorizer(ctx context.Context, c config, logger *log.Logger) (authz.Authorizer, error) {
	if c.OpenFGAAPIURL == "" {
		logger.Printf("authorization disabled: OPENFGA_API_URL is empty")
		return authz.AllowAll{}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		a, err := authz.NewOpenFGA(ctx, authz.OpenFGAConfig{APIURL: c.OpenFGAAPIURL, StoreName: c.OpenFGAStoreName})
		if err == nil {
			logger.Printf("authorization: OpenFGA store %s, model %s", a.StoreID, a.ModelID)
			return a, nil
		}
		logger.Printf("OpenFGA bootstrap failed, retrying: %v", err)
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("bootstrapping OpenFGA: %w", err)
		case <-time.After(2 * time.Second):
		}
	}
}
