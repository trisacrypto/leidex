package mcp_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trisacrypto/lei"
	"github.com/trisacrypto/leidex/pkg/gleif"
	"github.com/trisacrypto/leidex/pkg/mcp"
)

const (
	rotationalLEI  = "254900PW6PJ4W0Q4HH25"
	rotationalName = "Rotational Labs"
	gleifLEI       = "506700GE1G29325QX363"
	badChecksum    = "254900PW6PJ4W0Q4HH26"

	// A stand-in for the body of a reply from the GLEIF API.
	gleifBody = `{"data":[{"type":"lei-records","id":"254900PW6PJ4W0Q4HH25"}]}`
)

func TestListTools(t *testing.T) {
	var result struct {
		Tools []struct {
			Name        string `json:"name"`
			Annotations struct {
				ReadOnlyHint bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	rpc(t, "tools/list", map[string]any{}, &result)

	names := make([]string, 0, len(result.Tools))
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
		require.True(t, tool.Annotations.ReadOnlyHint, "expected the %s tool to be annotated as read only", tool.Name)
	}

	require.ElementsMatch(t, []string{"validate_lei", "lookup_lei", "lookup_entity", "search_entity"}, names, "expected exactly the LEI and entity tools to be registered")
}

// NOTE: every case that reaches the upstream uses one of the 60 requests per minute
// that the default GLEIF client is limited to, so many repeated runs in one process
// (e.g. with -count) will block on the rate limit.
func TestCallTool(t *testing.T) {
	tests := []struct {
		name     string
		tool     string
		args     map[string]any
		upstream *upstream
		resource string     // GLEIF resource that is expected to be requested
		params   url.Values // expected query of the GLEIF request, nil if none is expected
		expected string     // expected structured content as JSON if the call succeeds
		err      string     // expected error text otherwise
	}{
		{
			name:     "validate_lei valid and invalid LEIs",
			tool:     "validate_lei",
			args:     map[string]any{"leis": []string{rotationalLEI, badChecksum}},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			expected: `{"results":[{"lei":"` + rotationalLEI + `","valid":true},{"lei":"` + badChecksum + `","valid":false,"error":"` + lei.ErrInvalidChecksum.Error() + `"}]}`,
		},
		{
			name:     "validate_lei no LEIs",
			tool:     "validate_lei",
			args:     map[string]any{"leis": []string{}},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			err:      mcp.ErrMissingLEI.Error(),
		},
		{
			name:     "lookup_lei single LEI",
			tool:     "lookup_lei",
			args:     map[string]any{"leis": []string{rotationalLEI}},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			resource: "lei-records",
			params:   url.Values{"filter[lei]": {rotationalLEI}},
			expected: gleifBody,
		},
		{
			name:     "lookup_lei multiple LEIs",
			tool:     "lookup_lei",
			args:     map[string]any{"leis": []string{rotationalLEI, gleifLEI}},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			resource: "lei-records",
			params:   url.Values{"filter[lei]": {rotationalLEI + "," + gleifLEI}, "page[size]": {"100"}},
			expected: gleifBody,
		},
		{
			name:     "lookup_lei empty LEI",
			tool:     "lookup_lei",
			args:     map[string]any{"leis": []string{rotationalLEI, ""}},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			err:      mcp.ErrMissingLEI.Error(),
		},
		{
			name:     "lookup_lei upstream not found",
			tool:     "lookup_lei",
			args:     map[string]any{"leis": []string{rotationalLEI}},
			upstream: &upstream{status: http.StatusNotFound, body: `{"errors":[]}`},
			resource: "lei-records",
			params:   url.Values{"filter[lei]": {rotationalLEI}},
			err:      gleif.StatusError(http.StatusNotFound).Error(),
		},
		{
			name:     "lookup_entity name",
			tool:     "lookup_entity",
			args:     map[string]any{"name": rotationalName},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			resource: "lei-records",
			params:   url.Values{"filter[entity.legalName]": {rotationalName}, "page[size]": {"10"}},
			expected: gleifBody,
		},
		{
			name:     "lookup_entity empty name",
			tool:     "lookup_entity",
			args:     map[string]any{"name": ""},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			err:      mcp.ErrMissingName.Error(),
		},
		{
			name:     "search_entity name",
			tool:     "search_entity",
			args:     map[string]any{"name": rotationalName},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			resource: "fuzzycompletions",
			params:   url.Values{"q": {rotationalName}, "field": {"entity.legalName"}, "page[size]": {"100"}},
			expected: gleifBody,
		},
		{
			name:     "search_entity empty name",
			tool:     "search_entity",
			args:     map[string]any{"name": ""},
			upstream: &upstream{status: http.StatusOK, body: gleifBody},
			err:      mcp.ErrMissingName.Error(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The default GLEIF client has no transport of its own, so replacing the
			// default transport intercepts its requests.
			transport := http.DefaultTransport
			http.DefaultTransport = tc.upstream
			t.Cleanup(func() { http.DefaultTransport = transport })

			var result struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
				StructuredContent json.RawMessage `json:"structuredContent"`
				IsError           bool            `json:"isError"`
			}
			rpc(t, "tools/call", map[string]any{"name": tc.tool, "arguments": tc.args}, &result)

			if tc.params == nil {
				require.Empty(t, tc.upstream.requests, "expected no request to be made to the GLEIF API")
			} else {
				require.Len(t, tc.upstream.requests, 1, "expected exactly one request to be made to the GLEIF API")

				req := tc.upstream.requests[0].URL
				require.Equal(t, "api.gleif.org/api/v1/"+tc.resource, req.Host+req.Path, "expected the request to be made to the GLEIF endpoint for the resource")
				require.Equal(t, tc.params, req.Query(), "expected the tool to use the GLEIF request for its query parameters")
			}

			require.Len(t, result.Content, 1, "expected a single content block in the tool result")
			require.Equal(t, "text", result.Content[0].Type, "expected the content of the tool result to be text")

			if tc.err != "" {
				require.True(t, result.IsError, "expected the tool result to be flagged as an error")
				require.Equal(t, tc.err, result.Content[0].Text, "expected the tool result to describe why the call failed")
				require.Empty(t, result.StructuredContent, "expected no structured content when the tool call fails")
				return
			}

			require.False(t, result.IsError, "expected the tool call to succeed")
			require.JSONEq(t, tc.expected, string(result.StructuredContent), "expected the output of the tool as structured content")
			require.JSONEq(t, tc.expected, result.Content[0].Text, "expected the text content to be the JSON of the structured content")
		})
	}
}

// Makes a JSON-RPC call to the MCP handler with a POST request and decodes the
// result of the call into result; fails the test if the call returns an RPC error.
func rpc(t *testing.T, method string, params, result any) {
	t.Helper()

	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err, "expected the JSON-RPC request to be marshaled")

	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	w := httptest.NewRecorder()
	mcp.Handler().ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, "expected the handler to reply to the request without a session")
	require.Equal(t, "application/json", w.Header().Get("Content-Type"), "expected a JSON reply rather than an event stream")

	var rep struct {
		ID     int             `json:"id"`
		Error  json.RawMessage `json:"error"`
		Result json.RawMessage `json:"result"`
	}

	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rep), "expected the body of the reply to be a JSON-RPC response")
	require.Equal(t, 1, rep.ID, "expected the response to be for the request that was made")
	require.Empty(t, rep.Error, "expected the JSON-RPC call to succeed")
	require.NoError(t, json.Unmarshal(rep.Result, result), "expected the result of the call to be decoded")
}

// An http.RoundTripper that records the requests it receives instead of making a
// network request, replying to all of them with the configured response.
type upstream struct {
	status   int
	body     string
	requests []*http.Request
}

func (u *upstream) RoundTrip(req *http.Request) (*http.Response, error) {
	u.requests = append(u.requests, req)

	return &http.Response{
		StatusCode:    u.status,
		Header:        http.Header{"Content-Type": {"application/vnd.api+json"}},
		Body:          io.NopCloser(strings.NewReader(u.body)),
		ContentLength: int64(len(u.body)),
		Request:       req,
	}, nil
}
