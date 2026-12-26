# Shimmering

Private source of truth for four launchers. Edit here, then deploy copies. No installed command should require this checkout, a Git worktree, or a link into `packages/`.

| Package | Runtime location | Update policy |
| --- | --- | --- |
| [Muse](packages/muse-shim) | `%LOCALAPPDATA%\Programs\muse\muse.exe` and `%USERPROFILE%\.local\bin\muse2.exe` | Build one Go binary for both names. Leave the official `muse.cmd` intact. |
| [Hand](packages/hand-shim) | `%USERPROFILE%\.config\opencode\_shared\hand-shim.cjs` | Resolve `hand-mcp@latest` at launch. |
| [Donsetch](packages/donsetch-shim) | `%USERPROFILE%\.config\opencode\_shared\donsetch-shim.cjs` | Resolve `donsetch@latest` at launch. |
| [REA](packages/rea-shim) | Bun global `rea-shim` | Independently installed. Importing source does not upgrade the global command. |

## Verify and deploy on Windows

- `npm test` runs package checks and Go tests. No workspace install is required.
- `npm run check:mcp` compares both OpenCode shims and their shared helper against installed bytes.
- `npm run sync:mcp` copies those three files into `_shared` and verifies them. The two entry points run from that flat installation, not from their source directories. `opencode mcp list` checks connectivity.
- Muse: `go -C packages/muse-shim build -o "$env:TEMP\muse.exe" .` in PowerShell. After testing, copy that executable to the two destinations above.
- REA: keep the Bun global install independent. Use a packed local tarball rather than linking the working tree. Do not publish the private workspace.

The shared MCP updater lives in `internal/`. It requires npm registry access and stores versioned installs under `%LOCALAPPDATA%\Programs\agent-mcp-latest`. No downloaded binaries belong in Git.

## Adding a shim

Use `packages/<name>-shim/` for its source, tests and package-specific docs. Add a row above and include its checks in `npm test`. Keep machine configuration, credentials and build outputs out of this repo.

## Import provenance

- Muse: `nathwn12/muse-shim` at `4f4e2a3`, including its equivalence fixtures.
- REA: `nathwn12/oc-collections` at `bb178e1`, `packages/rea-shim` only.
- Hand and Donsetch: the installed OpenCode `_shared` scripts and common updater.

These are source snapshots. The original repositories are not synchronized automatically.
