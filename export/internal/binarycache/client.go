package binarycache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

// Client checks whether HTTP binary caches can substitute store paths.
type Client struct {
	log  *slog.Logger
	urls []*url.URL
	// HTTPClient makes the requests to the binary caches.
	HTTPClient *http.Client
	// Concurrency is the maximum number of requests in flight.
	Concurrency int
	// Attempts is the maximum number of requests made for each lookup. A lookup that fails is treated as
	// unavailable, which adds the path's build inputs to an export, so transient failures are retried.
	Attempts int
	// RetryDelay is the time to wait before retrying a failed lookup.
	RetryDelay time.Duration
}

// NewClient creates a Client for the binary caches at urls. Caches that are not served over HTTP or HTTPS are
// skipped, so paths that only they hold are reported as unavailable. Store parameters in the query string, such as
// priority=30, are not sent to the binary cache.
func NewClient(log *slog.Logger, urls []string) *Client {
	var httpURLs []*url.URL
	for _, rawURL := range urls {
		u, err := url.Parse(rawURL)
		if err != nil {
			log.Warn("Skipping binary cache with an invalid URL", slog.String("url", rawURL), slog.Any("error", err))
			continue
		}
		if u.Scheme != "https" && u.Scheme != "http" {
			log.Warn("Skipping binary cache that is not served over HTTP", slog.String("url", rawURL))
			continue
		}
		u.RawQuery = ""
		httpURLs = append(httpURLs, u)
	}
	return &Client{
		log:         log,
		urls:        httpURLs,
		HTTPClient:  &http.Client{Timeout: 30 * time.Second},
		Concurrency: 16,
		Attempts:    3,
		RetryDelay:  time.Second,
	}
}

// FindAvailablePaths returns whether any of the binary caches can substitute each store path.
//
// A path whose lookup fails is reported as unavailable. A caller that exports the build inputs of unavailable
// paths then exports more than it needs to, rather than less.
func (c *Client) FindAvailablePaths(ctx context.Context, paths []string) (pathToAvailable map[string]bool, err error) {
	pathToAvailable = make(map[string]bool, len(paths))
	var m sync.Mutex
	var lookupErrs []error
	sem := make(chan struct{}, c.Concurrency)
	var wg sync.WaitGroup
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			available, errs := c.checkPath(ctx, p)
			m.Lock()
			defer m.Unlock()
			pathToAvailable[p] = available
			lookupErrs = append(lookupErrs, errs...)
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if len(lookupErrs) > 0 {
		c.log.Warn("Some binary cache lookups failed, so the export includes the build inputs of those paths",
			slog.Int("failedLookups", len(lookupErrs)),
			slog.Any("error", errors.Join(lookupErrs[:min(len(lookupErrs), 3)]...)))
	}
	return pathToAvailable, nil
}

func (c *Client) checkPath(ctx context.Context, storePath string) (available bool, errs []error) {
	hash, _, ok := strings.Cut(path.Base(storePath), "-")
	if !ok {
		return false, []error{fmt.Errorf("invalid store path %q", storePath)}
	}
	for _, u := range c.urls {
		available, err := c.checkNARInfoWithRetries(ctx, u.JoinPath(hash+".narinfo").String())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if available {
			return true, nil
		}
	}
	return false, errs
}

func (c *Client) checkNARInfoWithRetries(ctx context.Context, url string) (available bool, err error) {
	for attempt := range c.Attempts {
		if attempt > 0 {
			time.Sleep(c.RetryDelay)
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		available, err = c.checkNARInfo(ctx, url)
		if err != nil {
			continue
		}
		return available, nil
	}
	return false, err
}

func (c *Client) checkNARInfo(ctx context.Context, url string) (available bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return false, fmt.Errorf("failed to create request for %q: %w", url, err)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("failed to request %q: %w", url, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound, http.StatusForbidden, http.StatusUnauthorized:
		return false, nil
	}
	return false, fmt.Errorf("unexpected status %d from %q", resp.StatusCode, url)
}
