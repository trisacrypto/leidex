package mcp

import (
	"context"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/trisacrypto/lei"
	"github.com/trisacrypto/leidex/pkg/gleif"
)

type LEIList struct {
	LEIs []string `json:"leis" jsonschema:"one or more 20 character ISO 17442 legal entity identifiers"`
}

type EntityQuery struct {
	Name string `json:"name" jsonschema:"the legal name of the entity"`
}

type ValidationResult struct {
	Results []*LEIValidation `json:"results" jsonschema:"one result for each LEI submitted for validation in order of submission"`
}

type LEIValidation struct {
	LEI   string `json:"lei" jsonschema:"the LEI that was validated"`
	Valid bool   `json:"valid" jsonschema:"true if the LEI is valid, false otherwise"`
	Error string `json:"error,omitempty" jsonschema:"the error message if the LEI is not valid, empty if the LEI is valid"`
}

func ValidateLEITool(ctx context.Context, _ *mcp.CallToolRequest, in LEIList) (_ *mcp.CallToolResult, out ValidationResult, err error) {
	if len(in.LEIs) == 0 || slices.Contains(in.LEIs, "") {
		return nil, out, ErrMissingLEI
	}

	out = ValidationResult{
		Results: make([]*LEIValidation, 0, len(in.LEIs)),
	}

	for _, s := range in.LEIs {
		v := &LEIValidation{
			LEI: s,
		}
		if err := lei.LEI(s).Check(); err != nil {
			v.Error = err.Error()
			v.Valid = false
		} else {
			v.Valid = true
		}
		out.Results = append(out.Results, v)
	}

	return nil, out, nil
}

func LookupLEITool(ctx context.Context, _ *mcp.CallToolRequest, in LEIList) (_ *mcp.CallToolResult, out map[string]any, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	if len(in.LEIs) == 0 || slices.Contains(in.LEIs, "") {
		return nil, out, ErrMissingLEI
	}

	if len(in.LEIs) == 1 {
		out, err = gleif.LEILookup(ctx, in.LEIs[0])
	} else {
		out, err = gleif.BatchLEILookup(ctx, in.LEIs)
	}

	return nil, out, err
}

func LookupEntityTool(ctx context.Context, _ *mcp.CallToolRequest, in EntityQuery) (_ *mcp.CallToolResult, out map[string]any, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	if in.Name == "" {
		return nil, out, ErrMissingName
	}

	out, err = gleif.EntityLookup(ctx, in.Name)
	return nil, out, err
}

func SearchEntityTool(ctx context.Context, _ *mcp.CallToolRequest, in EntityQuery) (_ *mcp.CallToolResult, out map[string]any, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	if in.Name == "" {
		return nil, out, ErrMissingName
	}

	out, err = gleif.EntitySearch(ctx, in.Name)
	return nil, out, err
}
