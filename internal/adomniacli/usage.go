package adomniacli

// Usage is the help text of the adomnia command, shared by the desktop
// executable (main.go) and the standalone CLI (cmd/adomnia).
const Usage = `adOmnia command-line tools

Usage:
  adomnia run <collection-folder> [flags]  Run collection requests and test scripts
  adomnia lint <spec-or-collection>       Lint an OpenAPI document or collection
  adomnia openapi check <collection-folder> [flags]  Check OpenAPI spec drift
  adomnia stress <plan> [flags]           Run a flow stress plan
  adomnia mcp [flags]                     Serve adOmnia tools over MCP stdio
  adomnia version                         Print the CLI version
`
