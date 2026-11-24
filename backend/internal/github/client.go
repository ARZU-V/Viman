package github

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	githubapi "github.com/google/go-github/v68/github"
	"golang.org/x/oauth2"
)

type Client struct {
	config GithubConfig
}

func NewClient(config GithubConfig) *Client {
	return &Client{
		config: config,
	}
}

func (c *Client) appJWT() (string, error) {
	key, err := os.ReadFile(c.config.PrivateKey)
	if err != nil {
		return "", fmt.Errorf(
			"read GitHub private key: %w",
			err,
		)
	}

	privateKey, err := jwt.ParseRSAPrivateKeyFromPEM(key)
	if err != nil {
		return "", fmt.Errorf(
			"parse GitHub private key: %w",
			err,
		)
	}
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": c.config.AppID,
		"iat": now.Add(-60).Unix(),
		"exp": now.Add(9 * 60).Unix(),
	})
	signed, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf(
			"sign GitHub JWT: %w",
			err,
		)
	}

	return signed, nil
}

func (c *Client) installationClient(
	ctx context.Context,
) (*githubapi.Client, error) {

	if c.config.InstallationID == 0 {
		return nil, fmt.Errorf(
			"GitHub installation ID is not configured",
		)
	}

	jwtToken, err := c.appJWT()
	if err != nil {
		return nil, err
	}

	appClient := githubapi.NewClient(nil).
		WithAuthToken(jwtToken)

	token, _, err := appClient.Apps.CreateInstallationToken(
		ctx,
		c.config.InstallationID,
		&githubapi.InstallationTokenOptions{},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"create installation token: %w",
			err,
		)
	}

	ts := oauth2.StaticTokenSource(
		&oauth2.Token{
			AccessToken: token.GetToken(),
			TokenType:   "Bearer",
		},
	)

	return githubapi.NewClient(
		oauth2.NewClient(ctx, ts),
	), nil
}
