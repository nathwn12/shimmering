<div align="center">
  <h1>Shimmering</h1>
  <p><strong>One private home for every personal shim. Each launcher isolates a moving upstream behind a stable command.</strong></p>
  <p>
    <a href="#quick-start">Quick Start</a> •
    <a href="#packages">Packages</a> •
    <a href="#pin-mode">Pin Mode</a> •
    <a href="#deploy">Deploy</a> •
    <a href="#add-a-shim">Add a Shim</a>
  </p>
</div>

Private. Not published to npm. One directory per shim so a change to one never touches another.

## Why it exists

Upstream launchers drift. Each client config pins its own copy of a package name, an update lands, and now every config disagrees. Shimmering holds the source for four launchers, so a single reviewed edit changes the version every install follows.

- **One package, one blast radius:** a shim owns its own directory. Tests run per package.
- **Project home is not install home:** this repo is the source of truth, not a runtime target. Nothing here is symlinked into a live install.
- **Bare means latest:** no manual bump is needed for upstream moves.

## Quick Start

```powershell
git clone https://github.com/nathwn12/shimmering.git
cd shimmering
npm test
```

No workspace install is required. Tests are offline, except Muse, which compiles with Go.

## Packages

| Package | Command | Upstream it fronts |
| --- | --- | --- |
| [muse-shim](packages/muse-shim) | `muse`, `muse2` | Official Muse launcher chain |
| [hand-shim](packages/hand-shim) | `hand-shim.cjs` | `hand-mcp` |
| [donsetch-shim](packages/donsetch-shim) | `donsetch-shim.cjs` | `donsetch` |
| [rea-shim](packages/rea-shim) | `rea-shim` | `rea-agents` (morluto/rea) |

### Muse

A native Go shim that removes the `cmd.exe` + Node + PowerShell layers from startup without changing observable behaviour.

```
muse --version
muse exec --provider echo hi
```

- Installed as the same binary under two names; the official `muse.cmd` chain is untouched and stays reachable by explicit path.
- Falls back to the original chain whenever equivalence is not provable.
- Measured here: `--version` ~52 ms against ~546 ms for the original chain.

### Hand and Donsetch

Both are MCP stdio servers launched from OpenCode. They resolve their package version through a shared helper in `internal/mcp-latest.cjs`.

```
node hand-shim.cjs mcp
node donsetch-shim.cjs mcp --supervised
```

- Versioned installs land in `%LOCALAPPDATA%\Programs\agent-mcp-latest\<package>\<version>`.
- stdout carries JSON-RPC frames only; every diagnostic goes to stderr.
- Installed copies live flat in `~/.config/opencode/_shared`. Deployment is a copy, not a link.

### REA

One-line MCP launcher for [morluto/rea](https://github.com/morluto/rea). No upstream code, no install hook, no runtime dependency.

```
npx -y rea-shim@0.6.1
```

- Resolves `rea-agents@latest` with npx at launch, so every run uses the newest published upstream.
- `--doctor` prints the exact child command and exits 0, downloading nothing.
- Spawns through `ComSpec` on Windows so a GUI client that cannot resolve `npx.cmd` still starts.

## Pin Mode

Bare means latest. Two mode words control the update check: `pin` is a soft lock (pause the update checker, run the highest version already installed); `bare` is the default (check the registry, install latest, run latest, every time). The legacy `@pin` is an alias of `pin`.

| Invocation | Behaviour |
| --- | --- |
| `donsetch-shim mcp` | Bare (default): resolve npm latest, install if missing, run it. |
| `donsetch-shim mcp bare` | Bare, spelled out: same as above. |
| `donsetch-shim mcp pin` | Pin: use the highest version already installed. No network. |
| `donsetch-shim mcp @pin` | Legacy alias of `pin`: same behaviour. |
| `hand mcp pin`, `hand mcp bare` | Same pairing for `hand-mcp`. |
| `rea-shim pin` | Use the newest `rea-agents` already cached locally. No download. |
| `rea-shim bare` | Bare, spelled out: resolve `rea-agents@latest` with npx every launch. |
| `rea-shim @pin` | Legacy alias of `pin`: same behaviour. |
| `muse --version @pin`, `muse --version pin`, `muse --version bare` | Same dialect as the JS shims: strip the token; `pin`/`@pin` runs the installed binary with auto-update disabled, `bare` is the default. `pin` with `bare` is a conflict: exit 1, `muse-fast: conflicting mode tokens: pin and bare`. |

Mode tokens are exact and case-sensitive: `pin`, `bare`, `@pin`. `--pin`, `x@pin` and `@PIN` are not tokens; they pass through untouched and stay unsupported. Tokens are stripped before the child process, so nothing upstream ever sees them. Repeats are fine (`pin pin`). `pin` together with `bare` is a conflict: exit 1, `<prefix>: conflicting mode tokens: pin and bare` on stderr. Cold start still works: `pin` with an empty store installs once, then says so on stderr. The npm shims name the mode and version on stderr behind their own prefix: `pinned: <pkg>@<version> (update check skipped)` for pin, `bare: <pkg>@<version> (registry checked)` for bare.

**Never-breaks fallback:** bare mode still checks the registry on every launch, but if the registry is unreachable — or installing the newest version fails — the shim falls back to the newest valid install already in the store and says so on stderr (`bare: registry unavailable (...); using installed <pkg>@<version> (fallback)`), instead of dying with the MCP server. A corrupt or partial version directory is detected and repaired by reinstalling that version. Only bare mode with an empty store and a dead registry fails, and it fails with the registry error.

## Deploy

The repository is not a runtime location. Copy source outward:

| Package | Destination |
| --- | --- |
| Muse | `%LOCALAPPDATA%\Programs\muse\muse.exe` and `%USERPROFILE%\.local\bin\muse2.exe` |
| Hand | `%USERPROFILE%\.config\opencode\_shared\hand-shim.cjs` and its `hand-launch.cjs` entry |
| Donsetch | `%USERPROFILE%\.config\opencode\_shared\donsetch-shim.cjs` and its `donsetch-launch.cjs` entry |
| REA | Bun global `rea-shim`, installed from a tarball kept under `<artifacts-dir>/rea-shim/` |

```powershell
npm run sync:mcp     # copy both OpenCode shims and their helper into _shared
npm run check:mcp    # compare installed bytes against source, no writes
npm run doctor       # read-only: what is installed, what is missing, what drifted
opencode mcp list    # confirm both servers connect
```

Deploy target and store are configuration, not constants: `SHIMMERING_MCP_DEST` (or `sync-mcp --dest <dir>`) overrides the `_shared` destination, `AGENT_MCP_LATEST_DIR` overrides the version store, and `AGENT_MCP_REGISTRY` overrides the npm registry. Defaults: OpenCode `_shared`, `%LOCALAPPDATA%\Programs\agent-mcp-latest` on Windows (`~/.local/share/agent-mcp-latest` elsewhere), `https://registry.npmjs.org`.

Muse: `go -C packages/muse-shim build -trimpath -ldflags "-s -w" -o "$env:TEMP\muse.exe" .` (stripped: ~3.6 MB vs ~5.3 MB), test it, then copy it to both destinations.

REA: `npm pack --pack-destination <artifacts-dir>/rea-shim/rea-shim-<date>` inside the package, then install the tarball with Bun globally. Never pack into `%TEMP%` and never link the working tree: the global install pins the tarball path, so deleting it breaks `bun update -g`.

## Verification

| Check | Command | Proves |
| --- | --- | --- |
| Suite | `npm test` | Package contracts plus Go tests |
| Installed bytes | `npm run check:mcp` | Deployed shims match source |
| Live MCP | `opencode mcp list` | Both servers answer |

## Add a Shim

1. Create `packages/<name>-shim/` with its entry point, tests and a short README.
2. Add a row to the Packages table and to Deploy.
3. Include its checks in the root `npm test`.

Keep machine configuration, credentials and build output out of git. `node_modules/`, `*.exe`, `*.test` and `.env*` are ignored.

## Provenance

These are source snapshots, imported once and now maintained here.

- Muse: `nathwn12/muse-shim` at `4f4e2a3`, equivalence fixtures included.
- REA: `nathwn12/oc-collections` at `bb178e1`, `packages/rea-shim` only.
- Hand and Donsetch: the OpenCode `_shared` scripts and their shared helper.
