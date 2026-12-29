'use strict';
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const mcpLatest = require(path.join(__dirname, '..', 'internal', 'mcp-latest.cjs'));

const REPO = path.join(__dirname, '..');
let failures = 0;
const line = (ok, label, detail) => {
  if (!ok) failures += 1;
  console.log(`${ok ? 'ok  ' : 'MISS'} ${label}${detail ? ' — ' + detail : ''}`);
};

function versionOf(command, args) {
  try {
    // On Windows npm is a .cmd shim; resolve it explicitly instead of
    // shell:true (which trips DEP0190).
    let file = command;
    let argv = args;
    if (process.platform === 'win32' && command === 'npm') {
      file = process.execPath;
      argv = [path.join(path.dirname(process.execPath), 'node_modules', 'npm', 'bin', 'npm-cli.js'), ...args];
    }
    const r = spawnSync(file, argv, { encoding: 'utf8', windowsHide: true, timeout: 10000 });
    if (r.error || r.status !== 0) return null;
    return (r.stdout || '').trim().split(/\r?\n/)[0] || null;
  } catch { return null; }
}

function storeRoot() {
  if (process.env.AGENT_MCP_LATEST_DIR) return process.env.AGENT_MCP_LATEST_DIR;
  if (process.env.LOCALAPPDATA) return path.join(process.env.LOCALAPPDATA, 'Programs', 'agent-mcp-latest');
  if (process.env.XDG_DATA_HOME) return path.join(process.env.XDG_DATA_HOME, 'agent-mcp-latest');
  return path.join(os.homedir(), '.local', 'share', 'agent-mcp-latest');
}

function runText(file, args) {
  try {
    const r = spawnSync(file, args, { encoding: 'utf8', windowsHide: true, timeout: 10000 });
    return r.error || r.status !== 0 ? null : (r.stdout || '');
  } catch { return null; }
}

function sha256Hex(file) {
  return crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');
}

// Store validity comes from mcp-latest itself (installed()/entry()), not a
// name regex: a corrupt or partial version dir must not count as present.
function storeStatus(root, pkg) {
  let dirs = [];
  try {
    dirs = fs.readdirSync(root, { withFileTypes: true })
      .filter((e) => e.isDirectory() && /^\d+\.\d+\.\d+(?:-[\w.-]+)?$/.test(e.name))
      .map((e) => e.name);
  } catch { /* empty store */ }
  const valid = [];
  const corrupt = [];
  for (const version of dirs) {
    try { mcpLatest.entry(path.join(root, version), pkg, version); valid.push(version); }
    catch { corrupt.push(version); }
  }
  valid.sort(mcpLatest.compare);
  corrupt.sort(mcpLatest.compare);
  return { runnable: mcpLatest.installed(root, pkg), valid, corrupt };
}

console.log('shimmering doctor (read-only)');
line(true, 'node', process.version + ' at ' + process.execPath);
const npm = versionOf('npm', ['--version']);
line(Boolean(npm), 'npm', npm || 'not found — bare/launcher installs need it');
const go = versionOf('go', ['version']);
line(Boolean(go), 'go (muse-shim build)', go || 'not found — only needed to rebuild muse-shim');

const dest = process.env.SHIMMERING_MCP_DEST || path.join(os.homedir(), '.config', 'opencode', '_shared');
for (const [pkg, label] of [['hand-mcp', 'hand'], ['donsetch', 'donsetch']]) {
  const root = path.join(storeRoot(), pkg);
  const { runnable, valid, corrupt } = storeStatus(root, pkg);
  const ok = Boolean(runnable) && corrupt.length === 0;
  line(ok, label + ' store', valid.length
    ? 'runnable ' + runnable + '; valid ' + valid.join(', ') + (corrupt.length ? '; CORRUPT ' + corrupt.join(', ') : '')
    : 'no runnable install at ' + root + (corrupt.length ? '; CORRUPT ' + corrupt.join(', ') : ''));
}
for (const [src, name] of [
  ['internal/mcp-latest.cjs', 'mcp-latest.cjs'],
  ['internal/hand-launch.cjs', 'hand-launch.cjs'],
  ['packages/hand-shim/hand-shim.cjs', 'hand-shim.cjs'],
  ['packages/donsetch-shim/donsetch-shim.cjs', 'donsetch-shim.cjs'],
]) {
  const want = fs.readFileSync(path.join(REPO, src));
  const got = path.join(dest, name);
  let ok = false;
  try { ok = want.equals(fs.readFileSync(got)); } catch { ok = false; }
  line(ok, 'deployed ' + name, ok ? got : 'drift or missing at ' + got + ' (npm run sync:mcp)');
}
// donsetch-launch still lives only in the deployed dest (not in this repo
// or its sync list): report presence/syntax honestly instead of implying a
// sync check covers it. hand-launch.cjs is synced from the repo above.
for (const name of ['donsetch-launch.cjs']) {
  const got = path.join(dest, name);
  const syntax = fs.existsSync(got) ? runText(process.execPath, ['--check', got]) : null;
  line(syntax !== null, 'deployed ' + name, syntax !== null
    ? got + ' — deployed-only, syntax ok (not synced from repo)'
    : 'missing or unparsable at ' + got);
}

const museDir = process.env.LOCALAPPDATA ? path.join(process.env.LOCALAPPDATA, 'Programs', 'muse') : null;
if (museDir && fs.existsSync(museDir)) {
  let version = 'unknown';
  try { version = fs.readFileSync(path.join(museDir, '.muse-version'), 'utf8').trim(); } catch { /* keep unknown */ }
  const shim = path.join(museDir, 'muse.exe');
  line(fs.existsSync(shim), 'muse official chain + shim', 'official ' + version + (fs.existsSync(shim) ? ', shim ' + fs.statSync(shim).size + ' B' : ', shim muse.exe missing'));

  // The Go shim takes its fast path only when these four official-chain
  // files match the hashes pinned in packages/muse-shim/main.go; doctor
  // must say so when they do not (the shim then silently falls back).
  const mainGo = fs.readFileSync(path.join(REPO, 'packages', 'muse-shim', 'main.go'), 'utf8');
  const pinFor = (name) => {
    const m = mainGo.match(new RegExp(name + '\\s*=\\s*"([0-9a-f]{64})"'));
    return m ? m[1] : null;
  };
  const pinFiles = [
    ['pinMuseCmd', 'muse.cmd'],
    ['pinDefaultAccess', '.muse-default-access.ps1'],
    ['pinLauncher', '.muse-launcher.ps1'],
    ['pinTempCjs', '.muse-temp.cjs'],
  ];
  const pinBad = [];
  for (const [varName, file] of pinFiles) {
    const want = pinFor(varName);
    let got = null;
    try { got = sha256Hex(path.join(museDir, file)); } catch { /* missing counts below */ }
    if (!want || got !== want) pinBad.push(file + (want ? ' (pin mismatch)' : ' (no pin in main.go)'));
  }
  line(pinBad.length === 0, 'muse pin hashes (main.go vs install)', pinBad.length ? 'mismatch: ' + pinBad.join(', ') : 'all 4 match');

  const muse2Candidates = [
    path.join(museDir, 'muse2.exe'),
    path.join(os.homedir(), '.local', 'bin', 'muse2.exe'),
    ...(process.env.PATH || '').split(path.delimiter).filter(Boolean).map((d) => path.join(d, 'muse2.exe')),
  ];
  const muse2 = muse2Candidates.find((p) => fs.existsSync(p));
  if (muse2 && fs.existsSync(shim)) {
    let parity = false;
    try { parity = sha256Hex(muse2) === sha256Hex(shim); } catch { parity = false; }
    line(parity, 'muse.exe == muse2.exe parity', muse2 + (parity ? ' identical' : ' DIFFERS from ' + shim));
  } else {
    line(false, 'muse.exe == muse2.exe parity', 'muse2.exe not found (looked beside muse.exe, ~/.local/bin, PATH)');
  }

  if (fs.existsSync(shim)) {
    const buildInfo = runText('go', ['version', '-m', shim]) || '';
    const vcs = (buildInfo.match(/vcs\.revision=([0-9a-f]+)/) || [])[1] || null;
    const head = (runText('git', ['-C', REPO, 'rev-parse', 'HEAD']) || '').trim() || null;
    line(Boolean(vcs) && vcs === head, 'muse.exe vcs vs HEAD',
      'deployed ' + (vcs ? vcs.slice(0, 7) : 'unknown') + ' vs HEAD ' + (head ? head.slice(0, 7) : 'unknown') + (vcs && head && vcs === head ? ' — rebuilt from this tree' : ' — rebuild+redeploy needed (npm run build:muse)'));
  }
} else {
  line(false, 'muse official chain', museDir ? 'not found at ' + museDir : 'LOCALAPPDATA unset and no exe-relative install detected');
}

console.log(failures ? `doctor: ${failures} item(s) need attention` : 'doctor: all detected items present');
process.exitCode = failures ? 1 : 0;
