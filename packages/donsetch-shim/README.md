# donsetch-shim

<p align="center"><strong>Unofficial never-breaks MCP launcher for <a href="https://github.com/dondai44423/donsetch">donsetch</a>. Bare mode resolves the latest donsetch from npm; pin mode runs the newest installed copy with no network.</strong></p>

Upstream: [`donsetch`](https://github.com/dondai44423/donsetch) · npm: `donsetch`

## Run

```sh
node donsetch-shim.cjs mcp --supervised   # bare: latest (default)
node donsetch-shim.cjs mcp pin            # pin: highest installed, no network
node donsetch-shim.cjs mcp bare           # bare, spelled out
```

`pin` together with `bare` is a hard conflict: exit 1, `donsetch-shim: conflicting mode tokens: pin and bare` on stderr. `@pin` is the legacy alias of `pin`.

## Behaviour

- Resolves `donsetch@latest` from npm at launch, installs into the version store, runs it — stdout is JSON-RPC only, diagnostics on stderr.
- **Never-breaks fallback:** if the registry or install fails, runs the newest valid installed version and says so: `bare: registry unavailable (...); using installed donsetch@<version> (fallback)`.
- **Self-healing store:** installs are validated; corrupt version dirs are skipped or reinstalled. Installs time out instead of hanging startup.
- Store: `%LOCALAPPDATA%\Programs\agent-mcp-latest\donsetch\<version>` on Windows, `~/.local/share/agent-mcp-latest` elsewhere (override: `AGENT_MCP_LATEST_DIR`).

See the [root README](../../README.md#pin-mode) for modes and deploy, and [`donsetch`](https://github.com/dondai44423/donsetch) for the server itself.

## License

MIT (shim). Upstream [`donsetch`](https://github.com/dondai44423/donsetch) is AGPL-3.0.
