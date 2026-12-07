package mcp

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/trisacrypto/leidex/pkg"
)

const (
	ServiceName = "leidex"
)

func Handler() http.Handler {
	srv := mcp.NewServer(&mcp.Implementation{Name: ServiceName, Version: pkg.Version(false)}, nil)
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "validate_lei",
		Description: "Check the format and checksum of one or more LEIs without contacting GLEIF.",
		Annotations: readOnly,
	}, ValidateLEITool)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "lookup_lei",
		Description: "Fetch the GLEIF records for one or more LEIs.",
		Annotations: readOnly,
	}, LookupLEITool)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "lookup_entity",
		Description: "Fetch the GLEIF records for an entity by its exact legal name.",
		Annotations: readOnly,
	}, LookupEntityTool)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "search_entity",
		Description: "Fuzzy search GLEIF for entities whose legal name is similar to the name.",
		Annotations: readOnly,
	}, SearchEntityTool)

	return mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
		},
	)
}
