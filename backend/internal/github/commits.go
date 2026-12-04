package github

import (
	"context"
	"fmt"
	"time"

	githubapi "github.com/google/go-github/v68/github"
)

type Branch struct {
	Name      string `json:"name"`
	Commit    string `json:"commit"`
	Protected bool   `json:"protected"`
}

type Commit struct {
	SHA     string    `json:"sha"`
	Message string    `json:"message"`
	Author  string    `json:"author"`
	Avatar  string    `json:"avatar,omitempty"`
	Date    time.Time `json:"date"`
	URL     string    `json:"url"`
}

// ListBranches returns up to 100 branches of owner/repo.
func (c *Client) ListBranches(ctx context.Context, owner, repo string) ([]Branch, error) {
	client, err := c.installationClient(ctx)
	if err != nil {
		return nil, err
	}
	out := []Branch{}
	opts := &githubapi.BranchListOptions{ListOptions: githubapi.ListOptions{PerPage: 100}}
	branches, _, err := client.Repositories.ListBranches(ctx, owner, repo, opts)
	if err != nil {
		return nil, fmt.Errorf("list branches of %s/%s: %w", owner, repo, err)
	}
	for _, b := range branches {
		out = append(out, Branch{Name: b.GetName(), Commit: b.GetCommit().GetSHA(), Protected: b.GetProtected()})
	}
	return out, nil
}

// ListCommits returns one page (30 commits) of a branch's history, newest
// first, and whether there is another page.
func (c *Client) ListCommits(ctx context.Context, owner, repo, branch string, page int) ([]Commit, bool, error) {
	client, err := c.installationClient(ctx)
	if err != nil {
		return nil, false, err
	}
	if page < 1 {
		page = 1
	}
	list, resp, err := client.Repositories.ListCommits(ctx, owner, repo, &githubapi.CommitsListOptions{
		SHA:         branch,
		ListOptions: githubapi.ListOptions{PerPage: 30, Page: page},
	})
	if err != nil {
		return nil, false, fmt.Errorf("list commits of %s/%s@%s: %w", owner, repo, branch, err)
	}
	out := make([]Commit, 0, len(list))
	for _, rc := range list {
		cm := rc.GetCommit()
		author := cm.GetAuthor().GetName()
		if login := rc.GetAuthor().GetLogin(); login != "" {
			author = login
		}
		out = append(out, Commit{
			SHA:     rc.GetSHA(),
			Message: cm.GetMessage(),
			Author:  author,
			Avatar:  rc.GetAuthor().GetAvatarURL(),
			Date:    cm.GetAuthor().GetDate().Time,
			URL:     rc.GetHTMLURL(),
		})
	}
	return out, resp != nil && resp.NextPage != 0, nil
}

// CommentOnPR posts a comment on a pull request. It needs the GitHub App's
// "Pull requests: write" permission.
func (c *Client) CommentOnPR(ctx context.Context, owner, repo string, number int, body string) error {
	client, err := c.installationClient(ctx)
	if err != nil {
		return err
	}
	_, _, err = client.Issues.CreateComment(ctx, owner, repo, number, &githubapi.IssueComment{Body: &body})
	return err
}
