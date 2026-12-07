package mcp

import "errors"

var (
	ErrMissingLEI  = errors.New("at least one LEI is required")
	ErrMissingName = errors.New("entity name is required")
)
