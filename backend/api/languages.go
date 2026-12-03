package api

// Each shipped project's repo language, as GitHub says, for the review
// queue's language filter. It's asked for when a project ships (see submit),
// and RunRepoLanguages fills it in for ships already waiting whose language
// GitHub couldn't give then, or that shipped before languages were kept.

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/github"
)

// languageOf is a repo's main language as GitHub says: "" if there's
// nothing to say (no code, a private repo, or a repo that isn't on GitHub),
// or an error if GitHub couldn't be asked, so it's asked again later.
func (a *API) languageOf(ctx context.Context, repoURL string) (string, error) {
	if _, _, ok := github.ParseRepo(repoURL); !ok {
		return "", nil
	}
	if a.GitHub == nil {
		return "", errors.New("there's no GitHub client")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	language, err := a.GitHub.Language(ctx, repoURL)
	if errors.Is(err, github.ErrNotFound) {
		return "", nil
	}
	return language, err
}

// repoLanguage is languageOf for shipping: the language to save, or nil if
// GitHub couldn't be asked, which is logged and doesn't stop the ship.
func (a *API) repoLanguage(ctx context.Context, repoURL string) *string {
	language, err := a.languageOf(ctx, repoURL)
	if err != nil {
		if a.GitHub != nil {
			log.Printf("repo language of %s: %v", repoURL, err)
		}
		return nil
	}
	return &language
}

// RunRepoLanguages fills in missing repo languages every interval until ctx
// is done.
func (a *API) RunRepoLanguages(ctx context.Context, interval time.Duration) {
	for {
		if err := a.FillRepoLanguages(ctx); err != nil {
			log.Printf("repo languages: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// FillRepoLanguages asks GitHub for the language of each project waiting in
// review that doesn't have one yet. A repo GitHub can't answer about is left
// for next time; running out of GitHub's rate limit stops the pass there.
func (a *API) FillRepoLanguages(ctx context.Context) error {
	if a.GitHub == nil {
		return nil
	}
	projects, err := a.Queries.ListProjectsWithoutRepoLanguage(ctx)
	if err != nil {
		return err
	}
	for _, p := range projects {
		language, err := a.languageOf(ctx, deref(p.RepoUrl))
		switch {
		case errors.Is(err, github.ErrRateLimited):
			return err
		case err != nil:
			log.Printf("repo language of project %d: %v", p.ID, err)
			continue
		}
		if err := a.Queries.SetProjectRepoLanguage(ctx, db.SetProjectRepoLanguageParams{ID: p.ID, RepoLanguage: &language}); err != nil {
			return err
		}
	}
	return nil
}
