<h1 align="center">rea-shim guide</h1>

## One command

`npx -y rea-shim@0.6.1`

With no argument the launcher runs in bare mode: it resolves the latest upstream with npx and hands stdio to it. `--mcp` is an alias for the same path. The mode words `pin` and `bare` (and the legacy alias `@pin`) are accepted anywhere in the argument list and stripped before the child (see [Modes](#modes) and [Pinned mode](#pinned-mode)). `--version` prints the shim version, `--help` prints the short usage, and `--doctor` prints a read-only diagnostic.

## Modes

Mode tokens are exact, case-sensitive, and stripped from argv before the child process. Repeats are idempotent (`pin pin`); `pin` with `bare` is a hard error: exit 1, stderr `rea-shim: conflicting mode tokens: pin and bare`. Prefix and suffix forms (`--pin`, `@PIN`, `x@pin`, `pinner`) are not mode tokens and stay unknown arguments.

| Token | Mode | Behaviour | Stderr |
| --- | --- | --- | --- |
| `bare` (default) | bare | Check the registry, install latest, run latest, always. | `rea-shim: bare: rea-agents@latest (registry checked at launch)` |
| `pin`, `@pin` | pin | Soft lock: pause the update checker, run the highest version already installed. | `rea-shim: pinned: rea-agents@<version> (update check skipped)` |

## What it does

- Resolves the official latest `rea-agents@latest` with npx at run time, so every launch uses the newest published upstream. `--doctor` shows the resolved child command; no archive hash or vendor download lives in this package.
- Starts `cmd.exe /d /c npx -y rea-agents@latest mcp` on Windows and `npx -y rea-agents@latest mcp` elsewhere. The child owns stdout, which carries JSON-RPC frames only; shim diagnostics go to stderr, and the child's exit code is forwarded; if the child terminates by signal, the shim exits 1 and does not pass the raw signal on.
- Does not install or configure a native analysis engine. Ghidra, Hopper, IDA and Kuna are upstream's own provider setup (`npx rea-agents setup`); static JavaScript and .NET inspection need no engine.

## Why the shim

The shim is not a second MCP server. It is a latest-version resolver and a start diagnostic in front of the same upstream command you can run directly. What differs:

| Question | Direct: `npx -y rea-agents@latest mcp` in each client config | `rea-shim@0.6.1` |
| --- | --- | --- |
| Upstream version | Whatever each client config says. Configs drift apart. | `rea-agents@latest` for every install, resolved at launch. |
| Moving upstream | Edit every client config by hand. | Nothing to edit; npm `latest` moves and the next launch follows it. |
| Start failure | Only the client's error text. | Stderr trace names the child command. `--doctor` prints the exact child command, exits 0, downloads nothing. |
| Windows start | Depends on the client resolving `npx.cmd`. | The shim spawns the child through `ComSpec` (`cmd.exe /d /c ...`). |
| Exit status | Client sees the child exit directly. | Child exit code forwarded. If the child terminates by signal, the shim exits 1. |
| stdout | Upstream JSON-RPC frames only. | Same. The shim writes no stdout on the run path. |
| Native engines | Upstream's own setup. Nothing added. | Same. Nothing added. |
| Cost | No extra hop. | One extra builtins-only Node hop. No dependency, install hook, cache or config file. |

## The stdio entry

| Host | Child command |
| --- | --- |
| Windows | `cmd.exe /d /c npx -y rea-agents@latest mcp` |
| macOS / Linux | `npx -y rea-agents@latest mcp` |

The child is the MCP endpoint. stdout belongs to its JSON-RPC frames, one per line: the shim writes no stdout on the run path. Progress and failures go to stderr. The child's exit code is forwarded; if the child terminates by signal, the shim exits 1. There is no shim-owned protocol parsing, no session state and no target analysis.

## What it resolves

| Fact | Value |
| --- | --- |
| Package | `rea-agents` (morluto/rea) |
| Version | `latest` (resolved by npm at launch) |
| Entry | `npx -y rea-agents@latest mcp` |
| Provenance | npm registry `rea-agents@latest` and the `mcp.json` shipped at [morluto/rea](https://github.com/morluto/rea) |

The upstream spec is a plain constant in `bin/rea-shim.js`. Integrity comes from the published npm artifact for whatever `latest` resolves to, not from a shim-held archive hash. There is no shim download, cache, marker or version table. `--doctor` prints the exact child command for inspection.

## Configure it

There is no config file and no settings key. The upstream spec and the child command are constants in `bin/rea-shim.js`.

## Dependencies

The shim resolves the latest upstream with npx when the command runs; it ships no runtime dependency and no install hook. Upstream 7.1.0 was verified to start its MCP server and answers `initialize` and tools/list without Ghidra or JDK variables: a controlled run through this shim on 2026-12-11 returned `serverInfo {"name":"rea","version":"7.1.0"}`, protocol `2025-06-18`, 285 tools and exit 0. Native analysis providers are configured through upstream `npx rea-agents setup`, and static JavaScript/.NET inspection needs no engine. The legacy `--mcp` flag was accepted by upstream 7.1.0; `mcp` is the documented entry. Upstream 7.1.0 declared the same Node range (`^22.23.4 || ^24.22.1 || >=26.12.1`) as this package (npm registry, checked 2026-12-11).

## Pinned mode

Pass `pin` or its alias `@pin` anywhere in the argument list to stop resolving latest:

```sh
npx -y rea-shim@0.6.1 pin
```

Pinned mode makes no network request. It looks for an already installed `rea-agents` under, in order:

1. `REA_SHIM_NPX_CACHE` — delimiter-separated cache roots (a test seam; when set these roots are the only ones searched),
2. `%LOCALAPPDATA%\npm-cache\_npx` (the `_npx` root itself or a parent holding it),
3. the root reported by `npm config get cache`, a local command with no network access, run only when the earlier roots find nothing.

Each `_npx/*/node_modules/rea-agents/package.json` is parsed; entries named `rea-agents` with a valid version and an existing `bin` file are candidates. The highest version wins by strict semver precedence: major, minor and patch compared numerically (`1.10.0` beats `1.9.9`), and only when those tie are the prerelease identifiers compared (numeric identifiers numerically, alphanumeric ones lexically, a shorter identifier set losing to its longer extension, and a version without a prerelease ranking above one with it) — so `2.0.0-rc.1` beats `1.10.0`. The chosen install is run directly as `node <bin> mcp` with no npx and no mode token in the child arguments, and one stderr line names it:

```text
rea-shim: pinned: rea-agents@<version> (update check skipped)
```

If nothing is installed locally, the launcher retries the normal npx path exactly once with `npm_config_offline=true`, so it fails fast instead of downloading:

```text
rea-shim: pinned: no cached rea-agents; retrying once with npm_config_offline=true (no download)
rea-shim: pinned: rea-agents@latest (installed on first use; update check skipped)
```

`pin` and `@pin` are stripped and never reach the child. `--help`, `-h`, `--version` and `--doctor` behave as before and simply ignore them; `--doctor` still reports the npx child and adds one read-only line describing pinned mode.

## Multi-client configs

Every client below starts the same stdio server. Only the file and the top-level key differ. Each block is complete; copy it as-is.

### Claude Code

Project `.mcp.json`, or `~/.claude.json`:

```json
{
  "mcpServers": {
    "rea": {
      "command": "npx",
      "args": ["-y", "rea-shim@0.6.1"]
    }
  }
}
```

### Claude Desktop

`claude_desktop_config.json`: the same block:

```json
{
  "mcpServers": {
    "rea": {
      "command": "npx",
      "args": ["-y", "rea-shim@0.6.1"]
    }
  }
}
```

### Cursor

`~/.cursor/mcp.json`: the same block:

```json
{
  "mcpServers": {
    "rea": {
      "command": "npx",
      "args": ["-y", "rea-shim@0.6.1"]
    }
  }
}
```

### VS Code

`.vscode/mcp.json`. VS Code uses `servers`, not `mcpServers`:

```json
{
  "servers": {
    "rea": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "rea-shim@0.6.1"]
    }
  }
}
```

Windows note: a GUI client that cannot resolve `npx.cmd` needs the `cmd` wrapper. Use `"command": "cmd"` with `"args": ["/c", "npx", "-y", "rea-shim@0.6.1"]` (VS Code keeps `"type": "stdio"`).

## First investigation, worked example

Static JavaScript needs no engine. Set the target path and paste this prompt into your client:

```text
Use the rea MCP server for a first static pass over C:\targets\widget.bundle.js. Do not install or start any analysis engine.
1. Run analyze_web_bundle on the file. List entry modules, outbound endpoints (URL and method), and embedded secrets by type and location. Redact secret values.
2. Find the function that sends the sign-in request. Run trace_javascript_semantics on it. Report inputs, outputs, and branch conditions in plain words.
3. Run inspect_api_contract on each endpoint from step 1.
Report file and offset evidence for each claim. Stop after the inventory; do not rebuild or patch the bundle.
```

For a .NET assembly, use the managed inspectors (`inspect_managed_artifact`, then `inspect_managed_members`) and keep the same prompt shape. Both paths are static; neither needs Ghidra, Hopper, IDA or Kuna.

## Diagnostics

`npx -y rea-shim@0.6.1 --doctor` prints the Node version, the latest upstream, the exact child command and the transport contract. It is read-only: it creates no directory and downloads nothing.

The report includes:

- the Node version,
- the latest upstream and its provenance,
- the resolved child command,
- the transport contract.

It writes only to stdout, exits 0, creates no directory and downloads nothing. A start failure is different: it writes `rea-shim: cannot start child: ...` to stderr, leaves stdout empty and exits 1.

## Recovery

A missing or broken npx, an unsupported Node release or an upstream start failure is reported on stderr with status 1 or the child's own status; stdout stays a clean JSON-RPC channel. Correct the runtime, then rerun the same command. Upstream setup and provider configuration are documented at morluto/rea; this shim does not repair them.

## Boundaries

No upstream code in the tarball, no install-time script, no dependency, no download or persistence by the shim, no settings file, no `PATH` edit, no service, no shortcut and no background updater. Upgrades are tied to a shim release that moves the pin.

No administrator prompt, no scheduled task, no Start Menu or registry entry and no client configuration. The shim does not install a target, an analysis engine or a package. Upgrades move the pin in a reviewed shim release.

## Verification

`npm test` is an offline contract suite: a stub npx first on `PATH` drives the real CLI through `initialize` and tools/list and asserts stdout purity, byte-identical passthrough, exit-code forwarding, a read-only doctor and the absence of Craft Anything behavior. `npm run check` syntax-checks the shipped source. A controlled real-upstream handshake through the shim on 2026-12-11 (pinned `rea-agents@latest`) returned `serverInfo {"name":"rea","version":"7.1.0"}`, protocol `2025-06-18`, 285 tools and exit 0; the token-free transcript is kept with the release evidence. The independent gate is recorded outside the package; a contract-suite pass is not a claim about any analysis target.

## History

Versions 0.3.0 through 0.4.2 installed Craft Anything instead of serving REA. This restore returns the package to its original morluto/rea purpose; the released changelog entries are kept intact, including the Craft Anything ones. Version 0.5.1 aligned the package with OpenCode v2 conventions and 0.5.2 refreshed the npm-facing README; the release lane derived both versions from tags (see the changelog root-cause note).

## Links

- [npm](https://www.npmjs.com/package/rea-shim)
- [Package source](https://github.com/nathwn12/shimmering/tree/main/packages/rea-shim)
- [Guide](https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/docs/GUIDE.md)
- [Issues](https://github.com/nathwn12/shimmering/issues)
- [Releases](https://github.com/nathwn12/shimmering/releases)
- [REA upstream](https://github.com/morluto/rea)
- [MIT licence](https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/LICENSE)
