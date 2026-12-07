# Project Overview & Stack
- Language: Go 1.27+ (see `go.mod` for exact toolchain)
- Architecture: Gin server with a JSON API and MCP handlers

# Commands
- Test all: `go test -race ./...`
- Lint & format: `staticcheck ./...` and `gofmt -s -w .`
- Tidy modules: `go mod tidy`

# Go Conventions
- Always pass `context.Context` as the first parameter in I/O or network functions.
- Use `any` instead of `interface{}`.
- Do not use `errors.New` inside of functions, instead define errors as variables in an `errors.go` file and return the variable.

# Testing Rules
- Find the CI plan in the .github/workflows folder.
- Co-locate unit tests (`*_test.go`) next to implementation files.
- Prefer table-driven tests using `t.Run` subtests.
- Add a regression test for every bug fix when practical.
- Use `github.com/stretchr/testify/require` for assertions, ensure that all assertions have a message that describe what the test is checking for.

# PR Instructions
- Use conventional commits to describe the type of change, prefix the PR title with [FEAT] for features or [FIX] for bug fixes. You can also use the [CHORE], [DOCS], [STYLE], [REFACTOR], [PERF], and [TEST] prefixes where appropriate.
- Always run `staticcheck ./...` and `go test -race ./...` before committing.
