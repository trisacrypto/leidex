package server_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/trisacrypto/lei"
	"github.com/trisacrypto/leidex/pkg/api/v1"
	"github.com/trisacrypto/leidex/pkg/gleif"
	"github.com/trisacrypto/leidex/pkg/server"
)

const (
	rotationalLEI  = "254900PW6PJ4W0Q4HH25"
	rotationalName = "Rotational Labs"
	gleifLEI       = "506700GE1G29325QX363"

	// The content type and a stand-in for the body of a reply from the GLEIF API.
	gleifContentType = "application/vnd.api+json"
	gleifBody        = `{"data":[{"type":"lei-records","id":"254900PW6PJ4W0Q4HH25"}]}`
)

var errUpstream = errors.New("could not connect to the GLEIF API")

// A test case for a handler that looks up records in the GLEIF API.
type lookupTest struct {
	name     string
	query    string
	upstream *upstream
	params   url.Values // expected query of the GLEIF request, nil if none is expected
	status   int
	body     string    // expected body if the GLEIF reply is passed through
	reply    api.Reply // expected error reply otherwise
}

func TestValidateLEI(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const (
		badChecksum = "254900PW6PJ4W0Q4HH26"
		tooShort    = "25490"
		lowercase   = "254900pw6pj4w0q4hh25"
	)

	// The decoded JSON that is expected for the validation of a single LEI; the
	// error should be omitted from the JSON entirely when the LEI is valid.
	valid := func(s string) any {
		return map[string]any{"lei": s, "valid": true}
	}

	invalid := func(s string, err error) any {
		return map[string]any{"lei": s, "valid": false, "error": err.Error()}
	}

	missing := map[string]any{"success": false, "error": server.ErrMissingLEI.Error()}

	tests := []struct {
		name     string
		query    string
		status   int
		expected any // the decoded JSON of the expected reply
	}{
		{
			name:     "single valid LEI",
			query:    "lei=" + rotationalLEI,
			status:   http.StatusOK,
			expected: valid(rotationalLEI),
		},
		{
			name:     "single LEI with invalid checksum",
			query:    "lei=" + badChecksum,
			status:   http.StatusOK,
			expected: invalid(badChecksum, lei.ErrInvalidChecksum),
		},
		{
			name:     "single LEI with invalid length",
			query:    "lei=" + tooShort,
			status:   http.StatusOK,
			expected: invalid(tooShort, lei.InvalidLength(len(tooShort))),
		},
		{
			name:     "single LEI with invalid character",
			query:    "lei=" + lowercase,
			status:   http.StatusOK,
			expected: invalid(lowercase, lei.InvalidChar(6, 'p')),
		},
		{
			name:     "multiple valid LEIs",
			query:    "lei=" + rotationalLEI + "&lei=" + gleifLEI,
			status:   http.StatusOK,
			expected: []any{valid(rotationalLEI), valid(gleifLEI)},
		},
		{
			name:     "multiple invalid LEIs",
			query:    "lei=" + tooShort + "&lei=" + badChecksum,
			status:   http.StatusOK,
			expected: []any{invalid(tooShort, lei.InvalidLength(len(tooShort))), invalid(badChecksum, lei.ErrInvalidChecksum)},
		},
		{
			name:     "valid and invalid LEIs",
			query:    "lei=" + badChecksum + "&lei=" + rotationalLEI + "&lei=" + lowercase,
			status:   http.StatusOK,
			expected: []any{invalid(badChecksum, lei.ErrInvalidChecksum), valid(rotationalLEI), invalid(lowercase, lei.InvalidChar(6, 'p'))},
		},
		{
			name:     "duplicate LEIs",
			query:    "lei=" + rotationalLEI + "&lei=" + rotationalLEI,
			status:   http.StatusOK,
			expected: []any{valid(rotationalLEI), valid(rotationalLEI)},
		},
		{
			name:     "no LEI",
			query:    "",
			status:   http.StatusBadRequest,
			expected: missing,
		},
		{
			name:     "empty LEI",
			query:    "lei=",
			status:   http.StatusBadRequest,
			expected: missing,
		},
		{
			name:     "empty LEI with valid LEI",
			query:    "lei=" + rotationalLEI + "&lei=",
			status:   http.StatusBadRequest,
			expected: missing,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/lei/validate?"+tc.query, nil)

			srv := &server.Server{}
			srv.ValidateLEI(c)

			require.Equal(t, tc.status, w.Code, "expected a 200 if every LEI could be checked, even if they are not valid")
			require.Equal(t, "application/json; charset=utf-8", w.Header().Get("Content-Type"), "expected a JSON reply")

			var actual any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &actual), "expected the body of the reply to be valid JSON")
			require.Equal(t, tc.expected, actual, "expected an object for one LEI or an array with a result for each LEI in query order")
		})
	}
}

func TestLookupLEI(t *testing.T) {
	tests := []lookupTest{
		{
			name:     "single LEI",
			query:    "lei=" + rotationalLEI,
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			params:   url.Values{"filter[lei]": {rotationalLEI}},
			status:   http.StatusOK,
			body:     gleifBody,
		},
		{
			name:     "multiple LEIs",
			query:    "lei=" + rotationalLEI + "&lei=" + gleifLEI,
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			params:   url.Values{"filter[lei]": {rotationalLEI + "," + gleifLEI}, "page[size]": {"100"}},
			status:   http.StatusOK,
			body:     gleifBody,
		},
		{
			name:     "no LEI",
			query:    "",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrMissingLEI),
		},
		{
			name:     "empty LEI",
			query:    "lei=" + rotationalLEI + "&lei=",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrMissingLEI),
		},
		{
			name:     "upstream not found",
			query:    "lei=" + rotationalLEI,
			upstream: &upstream{status: http.StatusNotFound, body: `{"errors":[]}`},
			params:   url.Values{"filter[lei]": {rotationalLEI}},
			status:   http.StatusNotFound,
			reply:    api.Error(gleif.StatusError(http.StatusNotFound)),
		},
		{
			name:     "upstream rate limited",
			query:    "lei=" + rotationalLEI + "&lei=" + gleifLEI,
			upstream: &upstream{status: http.StatusTooManyRequests, body: `{"errors":[]}`},
			params:   url.Values{"filter[lei]": {rotationalLEI + "," + gleifLEI}, "page[size]": {"100"}},
			status:   http.StatusTooManyRequests,
			reply:    api.Error(gleif.StatusError(http.StatusTooManyRequests)),
		},
		{
			name:     "upstream unreachable",
			query:    "lei=" + rotationalLEI,
			upstream: &upstream{err: errUpstream},
			params:   url.Values{"filter[lei]": {rotationalLEI}},
			status:   http.StatusInternalServerError,
			reply:    api.InternalError,
		},
	}

	runLookupTests(t, "/v1/lei/lookup", "lei-records", (*server.Server).LookupLEI, tests)
}

func TestLookupEntity(t *testing.T) {
	tests := []lookupTest{
		{
			name:     "single name",
			query:    "name=" + url.QueryEscape(rotationalName),
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			params:   url.Values{"filter[entity.legalName]": {rotationalName}, "page[size]": {"10"}},
			status:   http.StatusOK,
			body:     gleifBody,
		},
		{
			name:     "no name",
			query:    "",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrInvalidName),
		},
		{
			name:     "empty name",
			query:    "name=",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrInvalidName),
		},
		{
			name:     "multiple names",
			query:    "name=" + url.QueryEscape(rotationalName) + "&name=GLEIF",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrInvalidName),
		},
		{
			name:     "upstream not found",
			query:    "name=" + url.QueryEscape(rotationalName),
			upstream: &upstream{status: http.StatusNotFound, body: `{"errors":[]}`},
			params:   url.Values{"filter[entity.legalName]": {rotationalName}, "page[size]": {"10"}},
			status:   http.StatusNotFound,
			reply:    api.Error(gleif.StatusError(http.StatusNotFound)),
		},
		{
			name:     "upstream unreachable",
			query:    "name=" + url.QueryEscape(rotationalName),
			upstream: &upstream{err: errUpstream},
			params:   url.Values{"filter[entity.legalName]": {rotationalName}, "page[size]": {"10"}},
			status:   http.StatusInternalServerError,
			reply:    api.InternalError,
		},
	}

	runLookupTests(t, "/v1/entity/lookup", "lei-records", (*server.Server).LookupEntity, tests)
}

func TestSearchEntity(t *testing.T) {
	const partialName = "Rotational"

	tests := []lookupTest{
		{
			name:     "single name",
			query:    "name=" + partialName,
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			params:   url.Values{"q": {partialName}, "field": {"entity.legalName"}, "page[size]": {"100"}},
			status:   http.StatusOK,
			body:     gleifBody,
		},
		{
			name:     "name with spaces",
			query:    "name=" + url.QueryEscape(rotationalName),
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			params:   url.Values{"q": {rotationalName}, "field": {"entity.legalName"}, "page[size]": {"100"}},
			status:   http.StatusOK,
			body:     gleifBody,
		},
		{
			name:     "no name",
			query:    "",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrInvalidName),
		},
		{
			name:     "empty name",
			query:    "name=",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrInvalidName),
		},
		{
			name:     "multiple names",
			query:    "name=" + partialName + "&name=GLEIF",
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			status:   http.StatusBadRequest,
			reply:    api.Error(server.ErrInvalidName),
		},
		{
			name:     "upstream not found",
			query:    "name=" + partialName,
			upstream: &upstream{status: http.StatusNotFound, body: `{"errors":[]}`},
			params:   url.Values{"q": {partialName}, "field": {"entity.legalName"}, "page[size]": {"100"}},
			status:   http.StatusNotFound,
			reply:    api.Error(gleif.StatusError(http.StatusNotFound)),
		},
		{
			name:     "upstream unreachable",
			query:    "name=" + partialName,
			upstream: &upstream{err: errUpstream},
			params:   url.Values{"q": {partialName}, "field": {"entity.legalName"}, "page[size]": {"100"}},
			status:   http.StatusInternalServerError,
			reply:    api.InternalError,
		},
	}

	runLookupTests(t, "/v1/entity/search", "fuzzycompletions", (*server.Server).SearchEntity, tests)
}

// Runs each test case by calling the handler with a GET request to the endpoint,
// expecting any request to the GLEIF API to be made to the named resource.
//
// NOTE: every case that reaches the upstream uses one of the 60 requests per minute
// that the default GLEIF client is limited to, so many repeated runs in one process
// (e.g. with -count) will block on the rate limit.
func runLookupTests(t *testing.T, endpoint, resource string, handler func(*server.Server, *gin.Context), tests []lookupTest) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The default GLEIF client has no transport of its own, so replacing the
			// default transport intercepts its requests.
			transport := http.DefaultTransport
			http.DefaultTransport = tc.upstream
			t.Cleanup(func() { http.DefaultTransport = transport })

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, endpoint+"?"+tc.query, nil)

			handler(&server.Server{}, c)

			if tc.params == nil {
				require.Empty(t, tc.upstream.requests, "expected no request to be made to the GLEIF API")
			} else {
				require.Len(t, tc.upstream.requests, 1, "expected exactly one request to be made to the GLEIF API")

				req := tc.upstream.requests[0].URL
				require.Equal(t, "api.gleif.org/api/v1/"+resource, req.Host+req.Path, "expected the request to be made to the GLEIF endpoint for the resource")
				require.Equal(t, tc.params, req.Query(), "expected the lookup to use the GLEIF request for its query parameters")
			}

			require.Equal(t, tc.status, w.Code, "expected the status of the GLEIF reply to be returned")

			if tc.body != "" {
				require.Equal(t, gleifContentType, w.Header().Get("Content-Type"), "expected the content type of the GLEIF reply to be returned")
				require.Equal(t, tc.body, w.Body.String(), "expected the body of the GLEIF reply to be returned unmodified")
				return
			}

			var reply api.Reply
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply), "expected a JSON error reply when the GLEIF reply is not passed through")
			require.Equal(t, tc.reply, reply, "expected the error reply to describe why the lookup failed")
		})
	}
}

// An http.RoundTripper that records the requests it receives instead of making a
// network request, replying to all of them with the configured response or error.
type upstream struct {
	status   int
	body     string
	err      error
	requests []*http.Request
}

func (u *upstream) RoundTrip(req *http.Request) (*http.Response, error) {
	u.requests = append(u.requests, req)
	if u.err != nil {
		return nil, u.err
	}

	return &http.Response{
		StatusCode:    u.status,
		Header:        http.Header{"Content-Type": {gleifContentType}},
		Body:          io.NopCloser(strings.NewReader(u.body)),
		ContentLength: int64(len(u.body)),
		Request:       req,
	}, nil
}
