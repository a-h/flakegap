package checkcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/a-h/flakegap/store"
	"github.com/nix-community/go-nix/pkg/narinfo"
)

const maxNarinfoBytes = 1_000_000

// Problem is a store path whose files are missing or incomplete in a binary cache.
type Problem struct {
	// StorePath is the store path, e.g. /nix/store/<hash>-hello-2.12.3.
	StorePath string
	// Reason describes the missing or incomplete file.
	Reason string
}

// Checker checks that the narinfo file and the NAR file of each store path are in a binary cache. It downloads each
// narinfo file, which is small, and reads the size of each NAR file without downloading it.
type Checker struct {
	log      *slog.Logger
	files    store.Store
	storeURL string
	// Concurrency is the number of store paths that are checked at the same time.
	Concurrency int
}

// NewChecker creates a Checker for the Nix binary cache store at storeURL, which reads files with files.
func NewChecker(log *slog.Logger, files store.Store, storeURL string) *Checker {
	return &Checker{
		log:         log,
		files:       files,
		storeURL:    storeURL,
		Concurrency: 16,
	}
}

// Check returns the problems found with storePaths, sorted by store path.
func (c *Checker) Check(ctx context.Context, storePaths []string) (problems []Problem, err error) {
	var m sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, c.Concurrency)
	for _, storePath := range storePaths {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			reason := c.checkStorePath(ctx, storePath)
			if reason == "" {
				return
			}
			c.log.Debug("Found a problem", slog.String("storePath", storePath), slog.String("reason", reason))
			m.Lock()
			defer m.Unlock()
			problems = append(problems, Problem{StorePath: storePath, Reason: reason})
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	slices.SortFunc(problems, func(a, b Problem) int { return strings.Compare(a.StorePath, b.StorePath) })
	return problems, nil
}

// checkStorePath returns the reason that the files of storePath are missing or incomplete, or an empty string if
// they are present.
func (c *Checker) checkStorePath(ctx context.Context, storePath string) (reason string) {
	hash, _, ok := strings.Cut(path.Base(storePath), "-")
	if !ok || len(hash) != 32 {
		return "invalid store path"
	}
	narinfoURL, err := store.ResolveStoreFileURL(c.storeURL, hash+".narinfo")
	if err != nil {
		return err.Error()
	}
	body, err := c.files.Get(ctx, narinfoURL)
	if errors.Is(err, fs.ErrNotExist) {
		return "missing narinfo file " + narinfoURL
	}
	if err != nil {
		return fmt.Sprintf("failed to download narinfo file: %v", err)
	}
	ni, err := narinfo.Parse(io.LimitReader(body, maxNarinfoBytes))
	body.Close()
	if err != nil {
		return fmt.Sprintf("invalid narinfo file %s: %v", narinfoURL, err)
	}
	if ni.StorePath != storePath {
		return fmt.Sprintf("narinfo file %s is for %s", narinfoURL, ni.StorePath)
	}

	narURL, err := store.ResolveStoreFileURL(c.storeURL, ni.URL)
	if err != nil {
		return err.Error()
	}
	size, err := c.files.GetSize(ctx, narURL)
	if errors.Is(err, fs.ErrNotExist) {
		return "missing NAR file " + narURL
	}
	if err != nil {
		return fmt.Sprintf("failed to get the size of the NAR file: %v", err)
	}
	// A size of -1 means that the server did not send one, and a FileSize of 0 means that the narinfo file does not
	// record one.
	if size >= 0 && ni.FileSize > 0 && uint64(size) != ni.FileSize {
		return fmt.Sprintf("NAR file %s is %d bytes, expected %d", narURL, size, ni.FileSize)
	}
	return ""
}
