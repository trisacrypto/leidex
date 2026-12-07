package gleif_test

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/trisacrypto/leidex/pkg/gleif"
)

// The tests in this file run in synctest bubbles so that time is faked: blocking on
// the rate limit takes no real time and elapsed durations can be asserted exactly.

func TestDoRateLimit(t *testing.T) {
	tests := []struct {
		name     string
		requests int
		elapsed  time.Duration
	}{
		{"single request", 1, 0},
		{"at limit", gleif.Limit, 0},
		{"one over limit", gleif.Limit + 1, gleif.Window},
		{"two full windows", 2 * gleif.Limit, gleif.Window},
		{"into third window", 2*gleif.Limit + 30, 2 * gleif.Window},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, transport := newClient()
				start := time.Now()

				errs := doConcurrently(context.Background(), client, tc.requests)
				for _, err := range errs {
					require.NoError(t, err, "expected all requests to be sent without error")
				}

				require.Equal(t, tc.elapsed, time.Since(start), "expected requests over the limit to block until there is space in the window")

				sent := transport.Sent()
				require.Len(t, sent, tc.requests, "expected every request to reach the transport exactly once")

				for i := gleif.Limit; i < len(sent); i++ {
					require.GreaterOrEqual(t, sent[i].Sub(sent[i-gleif.Limit]), gleif.Window, "expected no more than the limit of requests in any window")
				}
			})
		})
	}
}

func TestDoSlidingWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, transport := newClient()
		start := time.Now()

		// Send half of the limit now and the other half 20 seconds later.
		for _, err := range doConcurrently(context.Background(), client, gleif.Limit/2) {
			require.NoError(t, err, "expected first half of requests to be sent without error")
		}

		time.Sleep(20 * time.Second)
		for _, err := range doConcurrently(context.Background(), client, gleif.Limit/2) {
			require.NoError(t, err, "expected second half of requests to be sent without error")
		}
		require.Equal(t, 20*time.Second, time.Since(start), "expected requests under the limit not to block")

		// The window is full, so the next request should only be sent once the first
		// half leaves the window, not when the second half does.
		for _, err := range doConcurrently(context.Background(), client, 1) {
			require.NoError(t, err, "expected the blocked request to be sent without error")
		}
		require.Equal(t, gleif.Window, time.Since(start), "expected the request to be sent as soon as the oldest request left the window")
		require.Len(t, transport.Sent(), gleif.Limit+1, "expected every request to reach the transport exactly once")
	})
}

func TestDoContext(t *testing.T) {
	tests := []struct {
		name    string
		ctx     func() (context.Context, context.CancelFunc)
		err     error
		elapsed time.Duration
	}{
		{
			name: "already canceled",
			ctx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, cancel
			},
			err:     context.Canceled,
			elapsed: 0,
		},
		{
			name: "deadline exceeded while blocked",
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 10*time.Second)
			},
			err:     context.DeadlineExceeded,
			elapsed: 10 * time.Second,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, transport := newClient()
				start := time.Now()

				// Fill the window so that the next request has to block.
				for _, err := range doConcurrently(context.Background(), client, gleif.Limit) {
					require.NoError(t, err, "expected the window to be filled without error")
				}

				ctx, cancel := tc.ctx()
				defer cancel()

				errs := doConcurrently(ctx, client, 1)
				require.ErrorIs(t, errs[0], tc.err, "expected the context error to be returned when the context is done")
				require.Equal(t, tc.elapsed, time.Since(start), "expected the request to stop blocking as soon as the context was done")
				require.Len(t, transport.Sent(), gleif.Limit, "expected the canceled request not to reach the transport")

				// Once the window has passed a full limit of requests should be sent
				// without blocking, since the canceled request should not use a slot.
				time.Sleep(gleif.Window - time.Since(start))
				for _, err := range doConcurrently(context.Background(), client, gleif.Limit) {
					require.NoError(t, err, "expected the next window to be filled without error")
				}
				require.Equal(t, gleif.Window, time.Since(start), "expected the canceled request not to count against the rate limit")
			})
		})
	}
}

// Returns a rate limited client whose requests are recorded rather than sent.
func newClient() (*gleif.Client, *recorder) {
	transport := &recorder{}
	client := &gleif.Client{}
	client.Transport = transport
	return client, transport
}

// Performs n requests with the client, each in its own goroutine, and returns the
// error from each of them after all of the requests have completed.
func doConcurrently(ctx context.Context, client *gleif.Client, n int) []error {
	var wg sync.WaitGroup
	errs := make([]error, n)

	for i := range n {
		wg.Go(func() {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.gleif.org/api/v1/lei-records", nil)
			if err != nil {
				errs[i] = err
				return
			}

			rep, err := client.Do(req)
			if err != nil {
				errs[i] = err
				return
			}
			errs[i] = rep.Body.Close()
		})
	}

	wg.Wait()
	return errs
}

// An http.RoundTripper that records when each request was sent instead of making a
// network request, replying to all of them with an empty 200 response.
type recorder struct {
	mu   sync.Mutex
	sent []time.Time
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, time.Now())

	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

// Sent returns the times that requests were sent in ascending order.
func (r *recorder) Sent() []time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()

	sent := slices.Clone(r.sent)
	slices.SortFunc(sent, time.Time.Compare)
	return sent
}
