<p align="center"><img src="assets/icon.svg" width="120" alt="rea-shim icon" /></p>
<h1 align="center">rea-shim</h1>
<p align="center"><strong>Unofficial one-line MCP launcher for REA. No upstream code or install hook: latest agent resolved by npx at run time.</strong></p>

<p align="center">
  <a href="https://www.npmjs.com/package/rea-shim"><img src="https://img.shields.io/npm/v/rea-shim" alt="npm version" /></a>
  <img src="https://img.shields.io/badge/platform-windows--macos--linux-2b3137" alt="Windows, macOS, Linux" />
  <a href="https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT licence" /></a>
</p>

## Install

Register the MCP server with the official OpenCode command, then restart your client:

```sh
opencode mcp add rea -- npx -y rea-shim@latest
```

Add `--global` to write the server into global config instead of project config.

### Wire it yourself

Add the block yourself:

```json
{
  "mcp": {
    "servers": {
      "rea": {
        "type": "local",
        "command": ["npx", "-y", "rea-shim@latest"]
      }
    }
  }
}
```

Config file: `~/.config/opencode/opencode.jsonc`. Claude Code, Claude Desktop, Cursor and VS Code configs: see the [guide](https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/docs/GUIDE.md#multi-client-configs).

### Offline or pinned

Install into the current project with npm instead:

```sh
npm i rea-shim@latest
```

npm links the `rea-shim` command declared in the package's `bin` field at `node_modules/.bin/rea-shim`. A local install is not put on your `PATH`, so bare `rea-shim` does not resolve outside npm scripts — run `./node_modules/.bin/rea-shim --doctor` instead (Windows: `.\node_modules\.bin\rea-shim.cmd --doctor`).

For a bare `rea-shim` on your `PATH` in every directory, install globally:

```sh
npm i -g rea-shim@latest
rea-shim --doctor
```

Or run it once with npx, installing nothing into your project:

```sh
npx -y rea-shim@latest
```

## Use it

One command starts the server: `npx -y rea-shim@latest`.

With no argument the launcher runs in bare mode: it resolves `rea-agents@latest` with npx and serves it as a stdio JSON-RPC server. `--mcp` is accepted as an alias for the same entry. `--doctor` prints a read-only diagnostic; `--version` and `--help` print the version and usage.

### Modes

Mode words are exact, case-sensitive tokens accepted anywhere in the argument list and stripped before the child. Repeats are fine (`pin pin`); `pin` with `bare` is a hard error: exit 1, stderr `rea-shim: conflicting mode tokens: pin and bare`.

| Token | Mode | Behaviour | Stderr |
| --- | --- | --- | --- |
| `bare` (default) | bare | Check the registry, install latest, run latest, always. | `rea-shim: bare: rea-agents@latest (registry checked at launch)` |
| `pin`, `@pin` | pin | Soft lock: pause the update checker, run the highest version already installed. | `rea-shim: pinned: rea-agents@<version> (update check skipped)` |

Prefix and suffix forms (`--pin`, `@PIN`, `x@pin`, `pinner`) are not mode tokens and stay unknown arguments.

### Pinned mode: no update check, no network

Add `pin` or its alias `@pin` anywhere in the argument list:

```sh
npx -y rea-shim@latest pin
```

Without a pin token the launcher resolves `rea-agents@latest` with npx every launch. With `pin` or `@pin` it makes no network request: it finds the highest `rea-agents` already installed in the local npx cache, runs `node <that install> mcp` directly, and writes one stderr line naming the version:

```text
rea-shim: pinned: rea-agents@<version> (update check skipped)
```

The cache search order is `REA_SHIM_NPX_CACHE` (delimiter-separated roots, a test seam), then `%LOCALAPPDATA%\npm-cache/_npx`, then the root reported by `npm config get cache`. If nothing is installed, the launcher falls back to the normal npx path once with `npm_config_offline=true` so it fails fast instead of downloading:

```text
rea-shim: pinned: no cached rea-agents; retrying once with npm_config_offline=true (no download)
rea-shim: pinned: rea-agents@latest (installed on first use; update check skipped)
```

`pin` and `@pin` are stripped and never reach the child. `--help`, `--version` and `--doctor` ignore them; `--doctor` reports the npx child and adds one read-only line describing pinned mode.

The shim has no config file and no settings key. The upstream spec and the child command are constants in `bin/rea-shim.js`. See the [guide](https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/docs/GUIDE.md) for more.

## Requirements

- Node `^22.23.4 || ^24.22.1 || >=26.12.1`.
- An MCP client.
- Windows, macOS or Linux, as supported by REA. No local Ghidra or JDK is needed just to start the MCP server. Deep native analysis needs a provider configured in REA.

## Status

**Experimental** — pre-release; interfaces may change.

## Links

- [Issues](https://github.com/nathwn12/shimmering/issues)
- [Releases](https://github.com/nathwn12/shimmering/releases)
- [Guide](https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/docs/GUIDE.md)
- [Upstream: morluto/rea](https://github.com/morluto/rea)
- [MIT licence](https://github.com/nathwn12/shimmering/blob/main/packages/rea-shim/LICENSE)
