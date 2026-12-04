package github

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	githubapi "github.com/google/go-github/v68/github"
	"golang.org/x/oauth2"
)

type Client struct {
	config GithubConfig

	mu          sync.Mutex
	token       string
	tokenExpiry time.Time
}

func NewClient(config GithubConfig) *Client {
	return &Client{
		config: config,
	}
}

// appJWT signs the short-lived JWT that proves we are the GitHub App.
func (c *Client) appJWT() (string, error) {
	key, err := os.ReadFile(c.config.PrivateKey)
	if err != nil {
		return "", fmt.Errorf("read GitHub private key: %w", err)
	}

	privateKey, err := jwt.ParseRSAPrivateKeyFromPEM(key)
	if err != nil {
		return "", fmt.Errorf("parse GitHub private key: %w", err)
	}

	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": c.config.AppID,
		// Backdate a minute to tolerate clock drift; GitHub allows at most
		// 10 minutes of lifetime. (time.Duration is nanoseconds, so a bare
		// -60 here would only be 60ns.)
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
	})
	signed, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("sign GitHub JWT: %w", err)
	}

	return signed, nil
}

// InstallationToken returns a token that acts as the app's installation:
// it can call the API and clone the installation's private repositories.
// Tokens live for an hour; this caches one until 5 minutes before expiry.
func (c *Client) InstallationToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Until(c.tokenExpiry) > 5*time.Minute {
		return c.token, nil
	}

	if c.config.InstallationID == 0 {
		return "", fmt.Errorf("GitHub installation ID is not configured")
	}

	jwtToken, err := c.appJWT()
	if err != nil {
		return "", err
	}

	appClient := githubapi.NewClient(nil).WithAuthToken(jwtToken)
	token, _, err := appClient.Apps.CreateInstallationToken(
		ctx,
		c.config.InstallationID,
		&githubapi.InstallationTokenOptions{},
	)
	if err != nil {
		return "", fmt.Errorf("create installation token: %w", err)
	}

	c.token = token.GetToken()
	c.tokenExpiry = token.GetExpiresAt().Time
	return c.token, nil
}

func (c *Client) installationClient(ctx context.Context) (*githubapi.Client, error) {
	token, err := c.InstallationToken(ctx)
	if err != nil {
		return nil, err
	}

	ts := oauth2.StaticTokenSource(&oauth2.Token{
		AccessToken: token,
		TokenType:   "Bearer",
	})

	return githubapi.NewClient(oauth2.NewClient(ctx, ts)), nil
}
