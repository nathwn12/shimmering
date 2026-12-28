<div align="center">
  <h1>Shimmering</h1>
  <p><strong>Never-breaks launchers for moving AI tools: one stable command in front of every upstream — always on latest, instantly pinnable offline.</strong></p>
  <p><code>muse</code> · <a href="https://github.com/nathwn12/hand"><code>hand</code></a> · <a href="https://github.com/dondai44423/donsetch"><code>donsetch</code></a> · <a href="https://github.com/morluto/rea"><code>rea</code></a></p>
  <p>
    <a href="https://github.com/nathwn12/shimmering/actions/workflows/test.yml"><img src="https://github.com/nathwn12/shimmering/actions/workflows/test.yml/badge.svg" alt="CI tests" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT license" /></a>
    <a href="#packages"><img src="https://img.shields.io/badge/MCP-stdio%20JSON--RPC-2b3137" alt="MCP stdio JSON-RPC" /></a>
  </p>
  <p><a href="#quick-start">Quick Start</a> • <a href="#packages">Packages</a> • <a href="#pin-mode">Pin / Bare</a> • <a href="#never-breaks-fallback">Never-Breaks</a> • <a href="#deploy">Deploy</a> • <a href="#verify">Verify</a></p>
</div>

Upstreams drift, client configs diverge, registries go down at launch. Shimmering holds one small, reviewed launcher per tool, so a single edit changes the version every install follows — and when latest cannot be reached, the newest good local install runs anyway.

| Problem | Shimmering |
| --- | --- |
| Every client config pins its own copy; an update lands and configs disagree | **Bare = latest everywhere:** resolve, install, run newest on every launch |
| Registry down or install fails ⇒ MCP server dies | **Never-breaks fallback:** run the newest valid local install, say so on stderr |
| Partial/corrupt install dead-ends forever | **Self-healing store:** installs are validated; corrupt dirs are skipped or reinstalled |
| An update breaks your workflow | **Pin:** soft lock — pause the update check, run highest installed, no network |
| What do I have, what is missing, what drifted? | **Doctor:** read-only detection across all four shims (`npm run doctor`) |

## Quick Start

**REA in one line** (no clone, newest upstream every run):

```sh
npx -y rea-shim@latest
```

**Clone, test, inspect** (offline suite; Muse compiles with Go):

```powershell
git clone https://github.com/nathwn12/shimmering.git
cd shimmering
npm test
npm run doctor
```

**Deploy the MCP shims** into OpenCode `_shared`:

```powershell
npm run sync:mcp
npm run check:mcp
opencode mcp list
```

## Packages

| Package | Command | Upstream it fronts | Run it |
| --- | --- | --- | --- |
| [muse-shim](packages/muse-shim) | `muse`, `muse2` | Official Muse launcher chain | `muse --version` |
| [hand-shim](packages/hand-shim) | `hand-shim.cjs` | [`hand`](https://github.com/nathwn12/hand) | `node hand-shim.cjs mcp` |
| [donsetch-shim](packages/donsetch-shim) | `donsetch-shim.cjs` | [`donsetch`](https://github.com/dondai44423/donsetch) | `node donsetch-shim.cjs mcp --supervised` |
| [rea-shim](packages/rea-shim) | `rea-shim` | [`rea`](https://github.com/morluto/rea) | `npx -y rea-shim@latest` |

One package, one blast radius: each shim owns its directory and tests. This repo is the source of truth, never a runtime target — nothing is symlinked into a live install.

### Muse

Native Go shim that removes the `cmd.exe` + Node + PowerShell layers from startup without changing observable behaviour, and falls back to the untouched official chain whenever equivalence is not provable.

```
muse --version
muse exec --provider echo hi
```

- **~10x faster startup:** `--version` ~52 ms vs ~546 ms for the original chain (measured).
- **Zero-break contract:** any doubt (changed official files, update due, env overrides, suspicious release metadata) routes to the original chain — loudly, once per fingerprint, when integrity changes.
- **Lean binary:** stripped build ~3.6 MB vs ~5.3 MB unstripped; installed as the same binary under both names.

### Hand and Donsetch

MCP stdio servers launched from OpenCode, resolving versions through the shared helper in [`internal/mcp-latest.cjs`](internal/mcp-latest.cjs): [`hand`](https://github.com/nathwn12/hand) (headless browser + Windows desktop automation) and [`donsetch`](https://github.com/dondai44423/donsetch) (web fetch/search/crawl/screenshot — no keys, no accounts). stdout carries JSON-RPC frames only; every diagnostic goes to stderr.

- Versioned installs land in a per-package store: `%LOCALAPPDATA%\Programs\agent-mcp-latest\<package>\<version>` on Windows, `~/.local/share/agent-mcp-latest` elsewhere (override: `AGENT_MCP_LATEST_DIR`).
- Installed copies live flat in `~/.config/opencode/_shared` — deployment is a copy, never a link.

### REA

One-line MCP launcher for [`rea`](https://github.com/morluto/rea): no upstream code, no install hook, no runtime dependency. Resolves `rea-agents@latest` with npx at launch; `--doctor` prints the exact child command (and the detected pin candidate) and exits 0 downloading nothing. Spawns through `ComSpec` on Windows so GUI clients that cannot resolve `npx.cmd` still start.

## Pin Mode

Bare means latest. `pin` is a soft lock: pause the update checker, run the highest version already installed, no network. `bare` is the default: check the registry, install latest, run latest, every time. `@pin` is the legacy alias of `pin` — same dialect in all four shims.

| Invocation | Behaviour |
| --- | --- |
| `donsetch-shim mcp` | Bare (default): resolve npm latest, install if missing, run it. |
| `donsetch-shim mcp bare` | Bare, spelled out: same as above. |
| `donsetch-shim mcp pin` / `@pin` | Pin: highest installed version. No network. |
| `hand-shim mcp pin` / `@pin`, `hand-shim mcp bare` | Same pairing for `hand`. |
| `rea-shim pin` / `@pin` | Newest cached `rea-agents`. No download. |
| `rea-shim bare` | Resolve `rea-agents@latest` with npx every launch. |
| `muse --version pin` / `@pin` / `bare` | Token stripped; pin runs the installed binary with auto-update disabled. |

- **Exact tokens only:** `pin`, `bare`, `@pin` — case-sensitive. `--pin`, `x@pin`, `@PIN` pass through untouched.
- **Stripped before the child:** upstream never sees a mode token. Repeats are fine (`pin pin`).
- **Conflict is a hard error:** `pin` + `bare` ⇒ exit 1, `<prefix>: conflicting mode tokens: pin and bare` on stderr.
- **Cold start works:** `pin` with an empty store installs once, then says so on stderr.
- **Named on stderr:** `pinned: <pkg>@<version> (update check skipped)` / `bare: <pkg>@<version> (registry checked)`.

## Never-Breaks Fallback

Bare still checks the registry on every launch — but if it is unreachable, or installing the newest version fails, the shim falls back to the newest **valid** install already in the store instead of dying with the MCP server:

```text
bare: registry unavailable (...); using installed <pkg>@<version> (fallback)
```

Corrupt or partial version directories never shadow a good older install: selection walks versions newest-first and uses the newest runnable one; a corrupt latest is reinstalled when that version is requested. Installs carry a timeout, so a hung registry cannot hang startup forever. Only bare + empty store + dead registry fails — with the registry error.

## Deploy

The repository is not a runtime location. Copy source outward:

| Package | Destination |
| --- | --- |
| Muse | `%LOCALAPPDATA%\Programs\muse\muse.exe` and `%USERPROFILE%\.local\bin\muse2.exe` |
| Hand | `%USERPROFILE%\.config\opencode\_shared\hand-shim.cjs` + its `hand-launch.cjs` entry |
| Donsetch | `%USERPROFILE%\.config\opencode\_shared\donsetch-shim.cjs` + its `donsetch-launch.cjs` entry |
| REA | Bun global `rea-shim`, from a tarball kept under `<artifacts-dir>/rea-shim/` |

`sync:mcp` copies only the two shims and their `mcp-latest.cjs` helper; the `hand-launch.cjs` / `donsetch-launch.cjs` spawn wrappers are deployed-side entries in `_shared`, not source files, and sync leaves them untouched.

```powershell
npm run sync:mcp     # copy both OpenCode shims and their helper into _shared
npm run check:mcp    # compare installed bytes against source, no writes
npm run doctor       # read-only: what is installed, what is missing, what drifted
opencode mcp list    # confirm both servers connect
```

Deploy target and store are configuration, not constants: `SHIMMERING_MCP_DEST` (or `sync-mcp --dest <dir>`) overrides the `_shared` destination, `AGENT_MCP_LATEST_DIR` overrides the version store, `AGENT_MCP_REGISTRY` overrides the npm registry.

Muse: `npm run build:muse` (stripped, ~3.6 MB), test it, then copy to both destinations.
REA: `npm pack --pack-destination <artifacts-dir>/rea-shim/rea-shim-<date>` in the package, then install the tarball with Bun globally — never pack into `%TEMP%`, never link the working tree (the global install pins the tarball path).

## Verify

| Check | Command | Proves |
| --- | --- | --- |
| Suite | `npm test` | Package contracts plus Go tests (offline) |
| Detector | `npm run doctor` | Toolchain, stores, deployed-byte drift, caches |
| Installed bytes | `npm run check:mcp` | Deployed shims match source exactly |
| Live MCP | `opencode mcp list` | Both servers answer |

**Troubleshooting:** `conflicting mode tokens` ⇒ drop `pin` or `bare`. A `(fallback)` stderr line ⇒ registry/install failed; the local install ran. A `doctor` MISS ⇒ run `npm run sync:mcp` or install the named tool. A muse fast-path-disabled warning ⇒ an official file changed (usually an update); fallback is already active until muse-shim is re-pinned.

## Add a Shim

1. Create `packages/<name>-shim/` with entry point, tests, and a short README.
2. Add a row to [Packages](#packages) and [Deploy](#deploy).
3. Include its checks in the root `npm test`.

Keep machine configuration, credentials, and build output out of git (`node_modules/`, `*.exe`, `.env*` are ignored).

- **Upstreams:** [`hand`](https://github.com/nathwn12/hand) · [`donsetch`](https://github.com/dondai44423/donsetch) · [`rea`](https://github.com/morluto/rea)

## License

[MIT](LICENSE)
