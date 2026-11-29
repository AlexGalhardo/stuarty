package wire_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

func kindOf(err error) string {
	if pe, ok := providers.AsError(err); ok {
		return pe.Kind
	}

	return ""
}

// A provider that never ends a task does not hold a worker for ever.
func TestEveryGivesUpOnATaskThatNeverEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := wire.Every(t.Context(), 2*time.Second,
			func(context.Context) error { return nil }, func() (bool, error) { return false, nil })

		if kindOf(err) != providers.KindTimeout || time.Since(start) != wire.MaxWait {
			t.Fatalf("err = %v after %s, want a timeout after %s", err, time.Since(start), wire.MaxWait)
		}
	})
}

// The task is paid for when it is polled, so a read that may pass is tried again; a refused key, a failure the
// provider declares and a cancelled job end it at once.
func TestEveryToleratesAReadThatMayPassAndNothingElse(t *testing.T) {
	var (
		down    = &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusServiceUnavailable}
		limited = &providers.Error{Kind: providers.KindRateLimited, Status: http.StatusTooManyRequests}
		slow    = &providers.Error{Kind: providers.KindTimeout}
		refused = &providers.Error{Kind: providers.KindAuth, Status: http.StatusUnauthorized}
	)

	for name, tc := range map[string]struct {
		reads []error // one per read; a read past the end succeeds
		judge error
		kind  string
		count int
	}{
		"four failures in a row pass":       {reads: []error{down, limited, slow, down}, count: 5},
		"a good read starts the count over": {reads: []error{down, down, down, down, nil, down, down}, count: 8},
		"the fifth in a row fails":          {reads: []error{down, down, down, down, down}, kind: down.Kind, count: 5},
		"a refused key fails at once":       {reads: []error{refused}, kind: refused.Kind, count: 1},
		"what the provider says is final":   {judge: down, kind: down.Kind, count: 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n := 0
				err := wire.Every(t.Context(), time.Second, func(context.Context) error {
					n++

					if n <= len(tc.reads) {
						return tc.reads[n-1]
					}

					return nil
				}, func() (bool, error) { return n > len(tc.reads), tc.judge })

				if kindOf(err) != tc.kind || n != tc.count {
					t.Errorf("err = %v after %d reads, want %q after %d", err, n, tc.kind, tc.count)
				}
			})
		})
	}
}

func TestEveryStopsWithTheJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())

		err := wire.Every(ctx, time.Second, func(context.Context) error {
			cancel()

			return nil
		}, func() (bool, error) { return false, nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want the cancellation", err)
		}
	})
}
