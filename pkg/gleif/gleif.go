package gleif

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

var apiURL = url.URL{
	Scheme: "https",
	Host:   "api.gleif.org",
	Path:   "/api/v1",
}

func LEILookupRequest(ctx context.Context, lei string) (req *http.Request, err error) {
	params := url.Values{
		"filter[lei]": {lei},
	}

	ep := apiURL.JoinPath("lei-records")
	ep.RawQuery = params.Encode()

	return http.NewRequestWithContext(ctx, http.MethodGet, ep.String(), nil)
}

func (c *Client) LEILookup(ctx context.Context, lei string) (_ map[string]any, err error) {
	var req *http.Request
	if req, err = LEILookupRequest(ctx, lei); err != nil {
		return nil, err
	}
	return c.JSON(req)
}

func LEILookup(ctx context.Context, lei string) (_ map[string]any, err error) {
	return client().LEILookup(ctx, lei)
}

func BatchLEILookupRequest(ctx context.Context, leis []string) (req *http.Request, err error) {
	params := url.Values{
		"filter[lei]": {strings.Join(leis, ",")},
		"page[size]":  {"100"},
	}

	ep := apiURL.JoinPath("lei-records")
	ep.RawQuery = params.Encode()

	return http.NewRequestWithContext(ctx, http.MethodGet, ep.String(), nil)
}

func (c *Client) BatchLEILookup(ctx context.Context, leis []string) (_ map[string]any, err error) {
	var req *http.Request
	if req, err = BatchLEILookupRequest(ctx, leis); err != nil {
		return nil, err
	}
	return c.JSON(req)
}

func BatchLEILookup(ctx context.Context, leis []string) (_ map[string]any, err error) {
	return client().BatchLEILookup(ctx, leis)
}

func EntityLookupRequest(ctx context.Context, legalName string) (req *http.Request, err error) {
	params := url.Values{
		"filter[entity.legalName]": {legalName},
		"page[size]":               {"10"},
	}

	ep := apiURL.JoinPath("lei-records")
	ep.RawQuery = params.Encode()

	return http.NewRequestWithContext(ctx, http.MethodGet, ep.String(), nil)
}

func (c *Client) EntityLookup(ctx context.Context, legalName string) (_ map[string]any, err error) {
	var req *http.Request
	if req, err = EntityLookupRequest(ctx, legalName); err != nil {
		return nil, err
	}
	return c.JSON(req)
}

func EntityLookup(ctx context.Context, legalName string) (_ map[string]any, err error) {
	return client().EntityLookup(ctx, legalName)
}

func EntitySearchRequest(ctx context.Context, fuzzyName string) (req *http.Request, err error) {
	params := url.Values{
		"q":          {fuzzyName},
		"field":      {"entity.legalName"},
		"page[size]": {"100"},
	}
	ep := apiURL.JoinPath("fuzzycompletions")
	ep.RawQuery = params.Encode()

	return http.NewRequestWithContext(ctx, http.MethodGet, ep.String(), nil)
}

func (c *Client) EntitySearch(ctx context.Context, fuzzyName string) (_ map[string]any, err error) {
	var req *http.Request
	if req, err = EntitySearchRequest(ctx, fuzzyName); err != nil {
		return nil, err
	}
	return c.JSON(req)
}

func EntitySearch(ctx context.Context, fuzzyName string) (_ map[string]any, err error) {
	return client().EntitySearch(ctx, fuzzyName)
}
