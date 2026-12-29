package googledrive

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/vukiman1/udemy-studio/internal/googleaccount"
)

const maxJitter = time.Second

var retryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second}

func (files *Files) retry(ctx context.Context, attempt func() error) error {
	for _, delay := range retryDelays {
		err := attempt()
		if !isWorthRetrying(err) {
			return err
		}
		if err := files.wait(ctx, delay); err != nil {
			return err
		}
	}
	return attempt()
}

func isWorthRetrying(err error) bool { return errors.Is(err, googleaccount.ErrUnreachable) }

func waitWithJitter(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay + rand.N(maxJitter)) //nolint:gosec // reason: spreads retries out, nothing secret depends on it
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
