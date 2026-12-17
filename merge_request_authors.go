package main

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"
)

type mrAuthorScope struct {
	token string
	org   string
	repo  string
}

type mrAuthorCacheEntry struct {
	authors []codeupUser
	expires time.Time
}

type mrAuthorCache struct {
	mu      sync.Mutex
	entries map[mrAuthorScope]mrAuthorCacheEntry
}

func (c *mrAuthorCache) get(scope mrAuthorScope) ([]codeupUser, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[scope]
	return entry.authors, ok && time.Now().Before(entry.expires)
}

func (c *mrAuthorCache) put(scope mrAuthorScope, authors []codeupUser) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[mrAuthorScope]mrAuthorCacheEntry)
	}
	now := time.Now()
	for key, entry := range c.entries {
		if !now.Before(entry.expires) {
			delete(c.entries, key)
		}
	}
	c.entries[scope] = mrAuthorCacheEntry{authors: authors, expires: now.Add(2 * time.Minute)}
}

func (c *yunxiaoClient) codeupAuthors(ctx context.Context, token string, selection mrSelection, requests []codeupRequestSummary, next bool) ([]codeupUser, error) {
	scope := mrAuthorScope{token: token, org: selection.org, repo: selection.repo}
	if authors, ok := c.mrAuthors.get(scope); ok {
		return authors, nil
	}

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	history := mrSelection{org: selection.org, repo: selection.repo, page: 1}
	seen := make(map[string]bool)
	var authors []codeupUser
	for history.page <= maxPages {
		batch, hasMore := requests, next
		if history != selection {
			var err error
			batch, hasMore, err = c.codeupRequests(ctx, token, history)
			if err != nil {
				return authors, err
			}
		}
		for _, request := range batch {
			author := request.Author
			if strconv.FormatInt(request.ProjectID, 10) != selection.repo || !codeupIDPattern.MatchString(author.UserID) || seen[author.UserID] {
				continue
			}
			seen[author.UserID] = true
			authors = append(authors, author)
		}
		if !hasMore {
			c.mrAuthors.put(scope, authors)
			return authors, nil
		}
		history.page++
	}
	return authors, errors.New("Codeup merge request author search exceeded the page limit")
}
