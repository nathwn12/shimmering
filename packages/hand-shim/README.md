# hand-shim

<p align="center"><strong>Unofficial never-breaks MCP launcher for <a href="https://github.com/nathwn12/hand">hand</a>. Bare mode resolves the latest hand-mcp from npm; pin mode runs the newest installed copy with no network.</strong></p>

Upstream: [`hand`](https://github.com/nathwn12/hand) · npm: `hand-mcp`

## Run

```sh
node hand-shim.cjs mcp          # bare: latest (default)
node hand-shim.cjs mcp pin      # pin: highest installed, no network
node hand-shim.cjs mcp bare     # bare, spelled out
```

`pin` together with `bare` is a hard conflict: exit 1, `hand-shim: conflicting mode tokens: pin and bare` on stderr. `@pin` is the legacy alias of `pin`.

## Behaviour

- Resolves `hand-mcp@latest` from npm at launch, installs into the version store, runs it — stdout is JSON-RPC only, diagnostics on stderr.
- **Never-breaks fallback:** if the registry or install fails, runs the newest valid installed version and says so: `bare: registry unavailable (...); using installed hand-mcp@<version> (fallback)`.
- **Self-healing store:** installs are validated; corrupt version dirs are skipped or reinstalled. Installs time out instead of hanging startup.
- Store: `%LOCALAPPDATA%\Programs\agent-mcp-latest\hand-mcp\<version>` on Windows, `~/.local/share/agent-mcp-latest` elsewhere (override: `AGENT_MCP_LATEST_DIR`).

See the [root README](../../README.md#pin-mode) for modes and deploy, and [`hand`](https://github.com/nathwn12/hand) for the server itself.

## License

MIT (shim). Upstream [`hand`](https://github.com/nathwn12/hand) is MIT.
