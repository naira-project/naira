package main

import (
	"fmt"
	"os"
	"time"

	"github.com/naira-project/naira/catalog/internal/catalog"

	"go-simpler.org/env"
	"gopkg.in/yaml.v3"
)

type config struct {
	Port                    int
	ReadHeadersTimeout      time.Duration
	ShutdownTimeout         time.Duration
	Plugins                 catalog.PluginConfigsByName
	PluginConnectionTimeout time.Duration
	PluginTimeout           time.Duration
	KeycloakBaseURL         string
	KeycloakRealm           string
	KeycloakIssuer          string
	OIDCBrowserAudience     string
	OIDCAPIAudience         string
	OpenFGAAPIURL           string
	OpenFGAStoreName        string
}

type envConfig struct {
	Port                    int           `env:"PORT" default:"8090"`
	ReadHeadersTimeout      time.Duration `env:"READ_HEADERS_TIMEOUT" default:"5s"`
	ShutdownTimeout         time.Duration `env:"SHUTDOWN_TIMEOUT" default:"5s"`
	PluginConfigFile        string        `env:"PLUGIN_CONFIG_FILE" default:"/etc/catalog/plugins.yaml"`
	PluginConnectionTimeout time.Duration `env:"PLUGIN_CONNECTION_TIMEOUT" default:"10s"`
	PluginTimeout           time.Duration `env:"PLUGIN_TIMEOUT" default:"5m"`
	KeycloakBaseURL         string        `env:"KEYCLOAK_BASE_URL"`
	KeycloakRealm           string        `env:"KEYCLOAK_REALM"`
	KeycloakIssuer          string        `env:"KEYCLOAK_ISSUER"`
	OIDCBrowserAudience     string        `env:"OIDC_BROWSER_AUDIENCE" default:"naira-portal"`
	OIDCAPIAudience         string        `env:"OIDC_API_AUDIENCE" default:"naira-catalog"`
	OpenFGAAPIURL           string        `env:"OPENFGA_API_URL"`
	OpenFGAStoreName        string        `env:"OPENFGA_STORE_NAME" default:"naira"`
}

type pluginConfig struct {
	Plugins map[string]pluginEntry `yaml:"plugins"`
}

type pluginEntry struct {
	Address  string `yaml:"address"`
	Schedule string `yaml:"schedule"`
}

func loadConfig() (config, error) {
	var raw envConfig
	if err := env.Load(&raw, nil); err != nil {
		return config{}, fmt.Errorf("load environment configuration: %w", err)
	}

	plugins, err := loadAndValidatePluginConfig(raw.PluginConfigFile)
	if err != nil {
		return config{}, fmt.Errorf("load plugin configuration: %w", err)
	}

	return config{
		Port:                    raw.Port,
		ReadHeadersTimeout:      raw.ReadHeadersTimeout,
		ShutdownTimeout:         raw.ShutdownTimeout,
		Plugins:                 plugins,
		PluginConnectionTimeout: raw.PluginConnectionTimeout,
		PluginTimeout:           raw.PluginTimeout,
		KeycloakBaseURL:         raw.KeycloakBaseURL,
		KeycloakRealm:           raw.KeycloakRealm,
		KeycloakIssuer:          raw.KeycloakIssuer,
		OIDCBrowserAudience:     raw.OIDCBrowserAudience,
		OIDCAPIAudience:         raw.OIDCAPIAudience,
		OpenFGAAPIURL:           raw.OpenFGAAPIURL,
		OpenFGAStoreName:        raw.OpenFGAStoreName,
	}, nil
}

func loadAndValidatePluginConfig(path string) (catalog.PluginConfigsByName, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read plugin configuration file %q: %w", path, err)
	}

	var c pluginConfig
	if err := yaml.Unmarshal(contents, &c); err != nil {
		return nil, fmt.Errorf("parse plugin configuration file %q: %w", path, err)
	}

	pluginConfigs := make(catalog.PluginConfigsByName, len(c.Plugins))
	for name, plugin := range c.Plugins {
		pluginConfigs[name] = catalog.PluginConfig{
			Address:  plugin.Address,
			Schedule: plugin.Schedule,
		}
	}
	if err := pluginConfigs.Validate(); err != nil {
		return nil, fmt.Errorf("validate plugin configuration: %w", err)
	}

	return pluginConfigs, nil
}
