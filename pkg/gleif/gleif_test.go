package gleif_test

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/trisacrypto/leidex/pkg/gleif"
)

const (
	// The tests in this file make requests to the live GLEIF API, so they are skipped
	// unless this environment variable is set to 1, true, on, or t.
	liveTestsEnv = "GLEIF_LIVE_API_TESTS"

	// The entity that is looked up in the live GLEIF API tests.
	rotationalLEI  = "254900PW6PJ4W0Q4HH25"
	rotationalName = "Rotational Labs"

	// The LEI of the GLEIF foundation, used so that batches have more than one LEI.
	gleifLEI = "506700GE1G29325QX363"
)

func TestLiveAPI(t *testing.T) {
	skipUnlessLive(t)

	tests := []struct {
		name  string
		call  func(context.Context) (map[string]any, error)
		names func(*testing.T, map[string]any) map[string]string
		leis  []string
		exact bool
	}{
		{
			name: "LEILookup",
			call: func(ctx context.Context) (map[string]any, error) {
				return gleif.LEILookup(ctx, rotationalLEI)
			},
			names: recordNames,
			leis:  []string{rotationalLEI},
			exact: true,
		},
		{
			name: "BatchLEILookup single LEI",
			call: func(ctx context.Context) (map[string]any, error) {
				return gleif.BatchLEILookup(ctx, []string{rotationalLEI})
			},
			names: recordNames,
			leis:  []string{rotationalLEI},
			exact: true,
		},
		{
			name: "BatchLEILookup multiple LEIs",
			call: func(ctx context.Context) (map[string]any, error) {
				return gleif.BatchLEILookup(ctx, []string{rotationalLEI, gleifLEI})
			},
			names: recordNames,
			leis:  []string{rotationalLEI, gleifLEI},
			exact: true,
		},
		{
			name: "EntityLookup",
			call: func(ctx context.Context) (map[string]any, error) {
				return gleif.EntityLookup(ctx, rotationalName)
			},
			names: recordNames,
			leis:  []string{rotationalLEI},
		},
		{
			name: "EntitySearch",
			call: func(ctx context.Context) (map[string]any, error) {
				return gleif.EntitySearch(ctx, rotationalName)
			},
			names: completionNames,
			leis:  []string{rotationalLEI},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()

			rep, err := tc.call(ctx)
			require.NoError(t, err, "expected the GLEIF API request to succeed")

			names := tc.names(t, rep)
			for _, lei := range tc.leis {
				require.Contains(t, names, lei, "expected the LEI to be in the results")
			}

			if tc.exact {
				require.ElementsMatch(t, tc.leis, slices.Collect(maps.Keys(names)), "expected only the requested LEIs to be in the results")
			}

			require.Contains(t, strings.ToLower(names[rotationalLEI]), strings.ToLower(rotationalName), "expected the Rotational Labs LEI to be returned with its legal name")
		})
	}
}

// Skips the test unless live GLEIF API tests are enabled in the environment.
func skipUnlessLive(t *testing.T) {
	t.Helper()

	switch strings.ToLower(strings.TrimSpace(os.Getenv(liveTestsEnv))) {
	case "1", "true", "on", "t":
		return
	default:
		t.Skipf("skipping live GLEIF API test: set $%s to on to run", liveTestsEnv)
	}
}

// Returns the legal names of the entities in an lei-records reply, keyed by LEI.
func recordNames(t *testing.T, rep map[string]any) map[string]string {
	t.Helper()

	names := make(map[string]string)
	for _, record := range data(t, rep) {
		lei := str(t, dig(t, record, "id"))
		require.Equal(t, lei, str(t, dig(t, record, "attributes", "lei")), "expected the record id to match the LEI in its attributes")
		names[lei] = str(t, dig(t, record, "attributes", "entity", "legalName", "name"))
	}
	return names
}

// Returns the completed names in a fuzzycompletions reply, keyed by the LEI of the
// record that the completion is related to.
func completionNames(t *testing.T, rep map[string]any) map[string]string {
	t.Helper()

	names := make(map[string]string)
	for _, completion := range data(t, rep) {
		lei := str(t, dig(t, completion, "relationships", "lei-records", "data", "id"))
		names[lei] = str(t, dig(t, completion, "attributes", "value"))
	}
	return names
}

// Returns the items in the data array of a JSON API reply.
func data(t *testing.T, rep map[string]any) []any {
	t.Helper()

	items, ok := dig(t, rep, "data").([]any)
	require.True(t, ok, "expected the data in the reply to be a JSON array")
	return items
}

// Walks nested JSON objects by key and returns the value at the end of the path.
func dig(t *testing.T, value any, path ...string) any {
	t.Helper()

	for _, key := range path {
		obj, ok := value.(map[string]any)
		require.True(t, ok, "expected a JSON object to look up the key %q in", key)
		require.Contains(t, obj, key, "expected the key to be in the JSON object")
		value = obj[key]
	}
	return value
}

// Asserts that the JSON value is a string and returns it.
func str(t *testing.T, value any) string {
	t.Helper()

	s, ok := value.(string)
	require.True(t, ok, "expected the JSON value to be a string, got %T", value)
	return s
}
