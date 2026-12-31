# openllmrouter CLI

Point your coding agent at a local OpenLLMRouter gateway, manage keys, or run the local MCP helper.

## Usage

Build the CLI from the workspace root:

```sh
npm run build -w cli
node cli/dist/index.js --help
```

Set `OPENLLMROUTER_URL` (default `http://localhost:3001`) and `OPENLLMROUTER_API_KEY` when targeting a remote or custom port.
For Codex CLI, prefer `npm run codex:router` (or `openllmrouter-codex.cmd` / `sh ./openllmrouter-codex`) so your default Codex login stays untouched.
