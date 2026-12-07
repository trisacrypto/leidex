# LEIDex: GLEIF MCP Server

Provides an MCP server interface to the GLEIF database for counterparty resolution.

## Local development

Copy `.env.template` to `.env` and adjust values. Build and run:

```bash
go build -o bin/ ./cmd/leidex/
./bin/leidex serve
```

Or use [Air](https://github.com/air-verse/air) with [`.air.toml`](.air.toml).

## License

This project is licensed under the BSD 3-Clause License. See [`LICENSE`](./LICENSE) for details.
