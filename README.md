# Harpy Radar MCP Server (Go)

Read-only [Model Context Protocol (MCP)](https://modelcontextprotocol.io) server built with the official Go SDK (`github.com/modelcontextprotocol/go-sdk/mcp`), matching `harpy-mcp-ts` 1:1 over the Harpy Radar REST API.

## Run

```bash
go test ./...
go run ./cmd/harpy-mcp-go
```

Environment variables:

- `HARPY_API_BASE_URL` (default: `http://localhost:3000`)
- `PORT` (default: `3003`)

MCP Streamable HTTP endpoint: `http://localhost:3003/mcp`
