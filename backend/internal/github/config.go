package github

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/spf13/viper"
)

// ErrNotConfigured indicates that no GitHub App settings were supplied.
// The API can still run without GitHub integration.
var ErrNotConfigured = errors.New("GitHub App is not configured")

type GithubConfig struct {
	PrivateKey     string
	ClientID       string
	AppID          int64
	InstallationID int64
	// WebhookSecret verifies webhook deliveries (GITHUB_WEBHOOK_SECRET).
	// Empty disables the webhook receiver.
	WebhookSecret string
}

// LoadConfig reads process environment variables first, then a local .env
// file for development. Process environment variables always take precedence.
func LoadConfig() (GithubConfig, error) {
	dotenv := viper.New()
	dotenv.SetConfigFile(".env")
	dotenv.SetConfigType("env")
	if err := dotenv.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return GithubConfig{}, fmt.Errorf("read GitHub .env configuration: %w", err)
		}
	}

	value := func(key string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		return dotenv.GetString(key)
	}

	appIDValue := value("GITHUB_APP_ID")
	installationIDValue := value("GITHUB_INSTALLATION_ID")
	privateKey := value("GITHUB_PRIVATE_KEY")
	clientID := value("GITHUB_CLIENT_ID")

	if appIDValue == "" && installationIDValue == "" && privateKey == "" {
		return GithubConfig{}, ErrNotConfigured
	}
	if appIDValue == "" {
		return GithubConfig{}, errors.New("GITHUB_APP_ID is required")
	}
	if installationIDValue == "" {
		return GithubConfig{}, errors.New("GITHUB_INSTALLATION_ID is required")
	}
	if privateKey == "" {
		return GithubConfig{}, errors.New("GITHUB_PRIVATE_KEY is required (path to the GitHub App private key PEM file)")
	}

	appID, err := strconv.ParseInt(appIDValue, 10, 64)
	if err != nil || appID <= 0 {
		return GithubConfig{}, fmt.Errorf("GITHUB_APP_ID must be a positive integer: %q", appIDValue)
	}
	installationID, err := strconv.ParseInt(installationIDValue, 10, 64)
	if err != nil || installationID <= 0 {
		return GithubConfig{}, fmt.Errorf("GITHUB_INSTALLATION_ID must be a positive integer: %q", installationIDValue)
	}

	return GithubConfig{
		PrivateKey:     privateKey,
		ClientID:       clientID,
		AppID:          appID,
		InstallationID: installationID,
		WebhookSecret:  value("GITHUB_WEBHOOK_SECRET"),
	}, nil
}
