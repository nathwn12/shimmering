# muse-fast

**A native Go shim for the official `muse` command: removes the `cmd.exe` + Node + PowerShell launcher layers from startup without changing observable behavior — `muse --version` measured at ~52 ms instead of ~546 ms.**

**First command:** run `muse --version` (or just `muse`). Nothing else changes.

- **Using `muse`?** Run it as usual; paths are in [Quick start](#quick-start).
- **Maintaining or re-pinning it?** Start at [After a muse update](#after-a-muse-update), [Tests](#tests) and [Build](#build).

[Quick start](#quick-start) • [What it does](#what-it-does) • [Measured performance](#measured-performance) • [Zero-break contract](#zero-break-contract) • [Pinned mode](#pinned-mode-pin) • [Rollback](#rollback) • [Reference](#reference)

## Quick start

Installed as two copies of the same binary:

| Command | Path | Resolution |
|---|---|---|
| `muse` | `%LOCALAPPDATA%\Programs\muse\muse.exe` | wins over `muse.cmd` in the same dir (PATHEXT: `.EXE` before `.CMD`) |
| `muse2` | `%USERPROFILE%\.local\bin\muse2.exe` | explicit alias; resolves the install dir via `%LOCALAPPDATA%\Programs\muse` |

Use it exactly as before:

```
muse --version
muse exec --provider echo hi
```

- **Original files untouched:** `muse.cmd`, `.muse-fast.cjs`, `.muse-default-access.ps1`, `.muse-launcher.ps1`, `.muse-temp.cjs` and `muse-bin-<version>.exe` are never modified. `muse.cmd` remains reachable by explicit path.
- **Undo:** delete the two installed copies — see [Rollback](#rollback).

## What it does

On the fast path the shim spawns `muse-bin-<version>.exe` directly with:

- **Exact argv transform:** same as `.muse-default-access.ps1` — `--disable-sandbox --disable-approval` injection rules, including the `exec` insertion point, value-option skipping, `--` handling, and help/override suppression, ported case-insensitively like PowerShell.
- **`MUSE_RELEASE_INFO`:** set from `.muse-release-info.json`, as the launcher does.
- **Inherited stdio and cwd:** parent ignores SIGINT so Ctrl+C reaches the child (same posture as the proven Node fast path).
- **Exit code:** propagated verbatim.

## Measured performance

Measured here (median, harness process spawn included); figures are approximate (~):

| Command | Original chain | muse-fast | Speedup |
|---|---|---|---|
| `muse --version` | ~546 ms | ~52 ms | ~10x |
| `muse --help` / `exec --help` | ~535 ms | ~60-70 ms | ~8x |
| `muse --bad-flag` (error path) | ~600 ms | ~80 ms | ~7x |
| `muse exec --provider echo hi` | ~1940 ms | ~1500 ms | ~1.3x (binary-internal session/context work dominates) |
| bare `muse` (interactive) | chain ~490 ms + binary init | binary init only | saves the fixed ~490 ms |

## Limits and caveats

- **Remaining `exec`/interactive latency is inside the binary** (session acceptance, context build; visible in `exec --json` timestamps).
- **`serve --listen` is not shimmed:** the binary's daemon protocol is where that work lives; it is not transparently shimmable without reimplementing a client, so this shim deliberately does not touch it.
- **Scope:** the fast path covers only the boring stable release shape ([guards](#fast-path-guards-all-must-pass)); anything else runs the original chain, and if a muse update changes the pinned files or release state, the fast path stays off until re-pinned ([After a muse update](#after-a-muse-update)).

## Zero-break contract

The fast path runs only when equivalence with the original chain is provable. Any doubt falls back to the original chain.

- **Fallback runs the official entry point itself:** `"%ComSpec%" /s /c ""%LOCALAPPDATA%\Programs\muse\muse.cmd" <args>"` with `MUSE_FAST_IN_SHIM=1` set, so whatever the installed chain becomes after an update is what runs.
- **Re-entry guard:** `MUSE_FAST_IN_SHIM=1` skips the fast path and lands in the PowerShell branch (`.muse-default-access.ps1`, exactly `muse.cmd`'s `:original` label), so a future `muse.cmd` invoking `muse` by name cannot loop.
- **Panic safety:** a panic anywhere in the shim is recovered, warned about loudly, and routed to the PowerShell branch.

### Fast-path guards (all must pass)

| Guard | Condition |
|---|---|
| Env overrides | No honored env override present (`MUSE_DEFAULT_SAFE_MODE`, `MUSE_CHANNEL`, `MUSE_SYNC_UPDATE`, `MUSE_UPDATE_INTERVAL_SECONDS`, `MUSE_INTERNAL_UPDATE`, `MUSE_LAUNCHER_INSTALL`, `MUSE_NO_AUTO_UPDATE`); empty/whitespace values count as absent, matching the PowerShell comparisons. |
| cwd | Not the protected `%USERPROFILE%\.config\muse` (symlink-resolved comparisons included). |
| Pinned files | SHA-256 of `muse.cmd`, `.muse-default-access.ps1`, `.muse-launcher.ps1`, `.muse-temp.cjs` matches the pins in `main.go`. |
| Update duty | No `.muse-update-notice`; update-check stamp fresh (< 3600 s), so the launcher's hourly background update duty stays with the launcher. |
| Release state | The boring stable shape: channel file `muse-stable`, version/release-info agree, version pattern, `state=public`, `urgency=none`, empty `notification_text`, no `min_version`, manifest URL is https on `lookaside.facebook.com` with matching `version`/`file` params. |
| Binary | The recorded `muse-bin-<version>.exe` exists (selection mirrors the launcher's version-file rule). |
| Temp selection | Faithful port of `.muse-temp.cjs` (process-env alternates only, as `.muse-fast.cjs` calls it) needs no relocation. |

## Fails loudly, falls back gracefully

Routine routings stay silent (the original launcher is behaving as designed): env overrides, protected cwd, update-notice pending, stamp stale (hourly duty), temp relocation needed.

Integrity failures — the shim can no longer prove equivalence, typically because a muse update changed the official files — fall back **and warn loudly, once per distinct fingerprint** (SHA-256 over the reason and the current contents of the pinned/state files; recorded in `%LOCALAPPDATA%\Programs\muse\.muse-fast-state`):

```
muse-fast: WARNING: official launcher files changed since muse-fast was pinned (a muse update?)
muse-fast: fast path disabled; using the original launcher until muse-fast is re-pinned (see the muse-fast README). MUSE_FAST_QUIET=1 silences this warning.
```

- **Loud reasons:** `pin:*`, `read:*`, `release-invalid`, `release-json`, `exe-missing`, `stamp-unreadable`.
- **Output never altered:** exit codes and stdout are never altered by the warning (stderr only, first occurrence per fingerprint).

### Diagnostics env vars

| Variable | Effect |
|---|---|
| `MUSE_FAST_DEBUG=1` | Print the bail reason to stderr on each bail (replaces the loud warning). |
| `MUSE_FAST_QUIET=1` | Silence loud warnings (fallback still happens). |
| `MUSE_FAST_IN_SHIM=1` | Internal re-entry marker; do not set by hand. |

## Mode tokens: `pin`, `bare`, `@pin`

Same dialect as the JS shims. A `pin` or `@pin` token anywhere in argv switches the shim from "resolve latest / auto-update" to **pinned**: no network, run the version already installed locally, and leave the official chain unable to auto-update. `bare` is the default spelling (check, run latest). Tokens are stripped and never reach a child process; every other token passes through byte-for-byte (so `muse --version @pin` and `muse --help @pin` still work). `pin` together with `bare` is a conflict: exit 1, `muse-fast: conflicting mode tokens: pin and bare`.

```
muse exec --provider echo hi @pin
muse-fast: pinned: muse@1.5.5-R11585.1 (update check skipped)
```

- **Exactly one stderr line**, naming the chosen version: from `.muse-version` in the install dir, else the numerically highest `muse-bin-<ver>.exe` present, else `unknown`. stdout is never written on the run path.
- **Exact tokens only:** `--pin`, `--tag=@pin`, `x@pin` and `@PIN` do not match. The bare `pin` word is stripped wherever it appears (same as `@pin`), so a prompt consisting of exactly `pin` cannot be sent to `muse exec` — use `./pin` or `\"pin\"` for that; `@pin` remains unambiguous.
- **Env delta, exactly three vars:** `MUSE_NO_AUTO_UPDATE=1`, `MUSE_SYNC_UPDATE=0`, `MUSE_INTERNAL_UPDATE=0`, set on the shim's own env so both branches inherit them.
- **Routes through the original launcher by design:** all three keys are in the fast-path env guard (`bailEnvKeys`), so pinned mode bails to the launcher chain, which honours them and skips its own update check. That is the contract, not a bug; no guard is weakened and bare mode is unchanged.
- **Nothing installed:** still says what happened on stderr (version `unknown`) and fails no worse than the chain already does.
- **Bare mode untouched:** no mode token (or `bare` alone) means no env delta, no stderr line, today's exact argv/env.

## Rollback

Delete the two installed copies in PowerShell; `muse` immediately resolves to the original `muse.cmd` chain again:

```
Remove-Item "$env:LOCALAPPDATA\Programs\muse\muse.exe"
Remove-Item "$env:USERPROFILE\.local\bin\muse2.exe"
```

Optionally also delete `.muse-fast-state` from the install dir.

## After a muse update

Nothing breaks: the first run after the update typically detects a pin or release mismatch, warns once, and uses the original chain (including its own update handling). An update that changes only unpinned files (new `muse-bin-<version>.exe`, `.muse-version`, valid release info) leaves the fast path on with no warning. To re-enable the fast path:

1. `pwsh -NoProfile -File tests\equivalence.ps1 -Mode Capture`
   (recaptures goldens from the new original chain).
2. Recompute the four hashes, update the `pin*` variables in `main.go`:
   `node -e "const c=require('crypto'),fs=require('fs');for(const n of ['muse.cmd','.muse-default-access.ps1','.muse-launcher.ps1','.muse-temp.cjs'])console.log(n,c.createHash('sha256').update(fs.readFileSync(process.argv[1]+'/'+n)).digest('hex'))" "$env:LOCALAPPDATA\Programs\muse"`
3. Rebuild and test: `go test ./...`, rebuild `dist\muse.exe`, run `pwsh -NoProfile -File tests\equivalence.ps1 -Mode Check -TargetExe dist\muse.exe`.
4. Copy the new binary over both install paths, re-run the check against both, and delete `.muse-fast-state` so the next integrity change warns.

If the update changed the *logic* of the PowerShell scripts (not just bytes), the ported transform/temp logic must be re-reviewed against them — the equivalence goldens are the oracle that will catch a divergence.

## Tests

- `go test ./...` — argv transform table, temp-selection scenarios, release validation, loud-reason classification, fingerprint stability, terminal fallback, plus end-to-end tests over temp fixture install dirs: `fastPlan` happy path (exe path, transformed args, `MUSE_RELEASE_INFO` child env), BOM-prefixed release info, invalid manifest ports, trailing-newline args (`--yolo\n`, `--workspace=A\n`), pin mismatch, and `run()` with `MUSE_FAST_IN_SHIM=1` (PowerShell fallback runs, `muse.cmd` never runs, exit code propagated).
- `pwsh -NoProfile -File tests\equivalence.ps1` — byte-exact stdout/stderr/exit oracle: goldens captured from the original `muse.cmd` chain (`-Mode Capture`, run before installing or after an update), replayed against a target (`-Mode Check -TargetExe <exe>`, repeatable), plus a `--version` startup budget (median of 3 runs, default ≤ 250 ms). 21 cases: version/help variants, unknown flag, missing values, echo-provider exec (including flag-order, `--yolo`, override, `--`, safe-mode, and empty-safe-mode variants), and argument quoting (spaces, JSON values).
- `.venv\Scripts\python.exe tests\tui-smoke.py` — interactive TUI parity under ConPTY (pywinpty in the project `.venv`): bare `muse --provider echo` through shim vs original must both reach the trust prompt and exit on Ctrl+C the same way.

## Build

Go (the toolchain lives at `C:\Program Files\Go\bin\go.exe` on this machine):

```
go build -trimpath -ldflags "-s -w" -o dist\muse.exe .
```

## Reference

| Task | Command | Details |
|---|---|---|
| Run | `muse --version` | Works like the original chain; fast path only on the boring stable shape |
| Unit tests | `go test ./...` | [Tests](#tests) |
| Equivalence check | `pwsh -NoProfile -File tests\equivalence.ps1 -Mode Check -TargetExe dist\muse.exe` | [Tests](#tests) |
| Recapture goldens | `pwsh -NoProfile -File tests\equivalence.ps1 -Mode Capture` | [After a muse update](#after-a-muse-update) |
| TUI smoke | `.venv\Scripts\python.exe tests\tui-smoke.py` | [Tests](#tests) |
| Build | `go build -trimpath -ldflags "-s -w" -o dist\muse.exe .` | [Build](#build) |
| Rollback | `Remove-Item "$env:LOCALAPPDATA\Programs\muse\muse.exe"` and `Remove-Item "$env:USERPROFILE\.local\bin\muse2.exe"` | [Rollback](#rollback) |
| Diagnose a fallback | `MUSE_FAST_DEBUG=1` | [Diagnostics env vars](#diagnostics-env-vars) |
