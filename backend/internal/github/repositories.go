package github

import (
	"context"
	"fmt"

	githubapi "github.com/google/go-github/v68/github"
)

type Repository struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	FullName      string `json:"fullName"`
	DefaultBranch string `json:"defaultBranch"`
	Private       bool   `json:"private"`
	CloneURL      string `json:"cloneUrl"`
	HTMLURL       string `json:"htmlUrl"`
}

func (c *Client) ListRepositories(
	ctx context.Context,
) ([]Repository, error) {

	client, err := c.installationClient(ctx)
	if err != nil {
		return nil, err
	}

	var repositories []Repository

	opts := &githubapi.ListOptions{
		PerPage: 100,
	}

	for {
		result, response, err :=
			client.Apps.ListRepos(
				ctx,
				opts,
			)

		if err != nil {
			return nil, fmt.Errorf(
				"list GitHub repositories: %w",
				err,
			)
		}

		for _, repo := range result.Repositories {
			repositories = append(
				repositories,
				Repository{
					ID:            repo.GetID(),
					Name:          repo.GetName(),
					FullName:      repo.GetFullName(),
					DefaultBranch: repo.GetDefaultBranch(),
					Private:       repo.GetPrivate(),
					CloneURL:      repo.GetCloneURL(),
					HTMLURL:       repo.GetHTMLURL(),
				},
			)
		}

		if response.NextPage == 0 {
			break
		}

		opts.Page = response.NextPage
	}

	return repositories, nil
}
