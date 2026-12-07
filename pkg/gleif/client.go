/*
Implements a default HTTP client for accessing the GLEIF API. Ensures that the client
rate limits requests to 60 requests per minute in order to honor respect the GLEIF API
restrictions and to be a good internet citizen.
*/
package gleif

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

const (
	// Limit is the maximum number of requests sent in any Window of time.
	Limit = 60

	// Window is the sliding period of time over which Limit is enforced.
	Window = time.Minute

	// Timeout is the default timeout for requests to the GLEIF API.
	Timeout = 10 * time.Second
)

// Client is an http.Client whose Do method is rate limited. The zero value is ready
// to use and is safe for concurrent use; it must not be copied after first use.
type Client struct {
	http.Client

	mu   sync.Mutex
	sent [Limit]time.Time // ring buffer of when the last Limit requests were sent
	next int              // index of the oldest entry in sent
}

// Do sends the request, first blocking for as long as is needed to ensure that no
// more than Limit requests are sent in any Window. If the request context is done
// before the request can be sent, the context error is returned and the canceled
// request does not count against the limit.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	if err := c.wait(req.Context()); err != nil {
		return nil, err
	}
	return c.Client.Do(req)
}

// Execute the request and return the JSON response as a map[string]any.
func (c *Client) JSON(req *http.Request) (_ map[string]any, err error) {
	var rep *http.Response
	if rep, err = c.Do(req); err != nil {
		return nil, err
	}
	defer rep.Body.Close()

	if rep.StatusCode != http.StatusOK {
		return nil, StatusError(rep.StatusCode)
	}

	out := make(map[string]any)
	if err = json.NewDecoder(rep.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// Blocks until a request can be sent without exceeding the rate limit or until the
// context is done, whichever happens first.
func (c *Client) wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		delay := c.claim()
		if delay <= 0 {
			return nil
		}

		// Another goroutine may take the slot that frees up after the delay, so loop
		// around and try to claim again rather than assuming the slot is ours.
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Records a request as being sent now and returns zero if there is space in the
// window; otherwise returns how long until the oldest request leaves the window.
func (c *Client) claim() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if free := c.sent[c.next].Add(Window); now.Before(free) {
		return free.Sub(now)
	}

	c.sent[c.next] = now
	c.next = (c.next + 1) % Limit
	return 0
}

//============================================================================
// Package Default Client
//============================================================================

var (
	defaultClient *Client
	initClient    sync.Once
)

func client() *Client {
	initClient.Do(func() {
		defaultClient = &Client{
			Client: http.Client{
				Timeout: Timeout,
			},
		}
	})
	return defaultClient
}

func Do(req *http.Request) (*http.Response, error) {
	return client().Do(req)
}

func JSON(req *http.Request) (_ map[string]any, err error) {
	return client().JSON(req)
}
