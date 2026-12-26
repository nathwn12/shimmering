'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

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

function installedVersions(root) {
  try {
    return fs.readdirSync(root, { withFileTypes: true })
      .filter((e) => e.isDirectory() && /^\d+\.\d+\.\d+/.test(e.name)).map((e) => e.name).sort();
  } catch { return []; }
}

function newestReaCache() {
  const roots = [];
  if (process.env.LOCALAPPDATA) roots.push(path.join(process.env.LOCALAPPDATA, 'npm-cache'));
  roots.push(path.join(os.homedir(), '.npm'));
  let best = null;
  for (const root of roots) {
    for (const base of [root, path.join(root, '_npx')]) {
      let entries;
      try { entries = fs.readdirSync(base, { withFileTypes: true }); } catch { continue; }
      for (const e of entries) {
        if (!e.isDirectory()) continue;
        try {
          const m = JSON.parse(fs.readFileSync(path.join(base, e.name, 'node_modules', 'rea-agents', 'package.json'), 'utf8'));
          if (m.name === 'rea-agents' && /^\d+\.\d+\.\d+/.test(m.version) && (!best || m.version > best)) best = m.version;
        } catch { /* not a rea install */ }
      }
    }
  }
  return best;
}

console.log('shimmering doctor (read-only)');
line(true, 'node', process.version + ' at ' + process.execPath);
const npm = versionOf('npm', ['--version']);
line(Boolean(npm), 'npm', npm || 'not found — bare/launcher installs need it');
const go = versionOf('go', ['version']);
line(Boolean(go), 'go (muse-shim build)', go || 'not found — only needed to rebuild muse-shim');

const dest = process.env.SHIMMERING_MCP_DEST || path.join(os.homedir(), '.config', 'opencode', '_shared');
for (const [pkg, label] of [['hand-mcp', 'hand'], ['donsetch', 'donsetch']]) {
  const versions = installedVersions(path.join(storeRoot(), pkg));
  line(versions.length > 0, label + ' store', versions.length ? versions.join(', ') : 'empty at ' + path.join(storeRoot(), pkg));
}
for (const [src, name] of [
  ['internal/mcp-latest.cjs', 'mcp-latest.cjs'],
  ['packages/hand-shim/hand-shim.cjs', 'hand-shim.cjs'],
  ['packages/donsetch-shim/donsetch-shim.cjs', 'donsetch-shim.cjs'],
]) {
  const want = fs.readFileSync(path.join(REPO, src));
  const got = path.join(dest, name);
  let ok = false;
  try { ok = want.equals(fs.readFileSync(got)); } catch { ok = false; }
  line(ok, 'deployed ' + name, ok ? got : 'drift or missing at ' + got + ' (npm run sync:mcp)');
}

const museDir = process.env.LOCALAPPDATA ? path.join(process.env.LOCALAPPDATA, 'Programs', 'muse') : null;
if (museDir && fs.existsSync(museDir)) {
  let version = 'unknown';
  try { version = fs.readFileSync(path.join(museDir, '.muse-version'), 'utf8').trim(); } catch { /* keep unknown */ }
  const shim = path.join(museDir, 'muse.exe');
  line(fs.existsSync(shim), 'muse official chain + shim', 'official ' + version + (fs.existsSync(shim) ? ', shim ' + fs.statSync(shim).size + ' B' : ', shim muse.exe missing'));
} else {
  line(false, 'muse official chain', museDir ? 'not found at ' + museDir : 'LOCALAPPDATA unset and no exe-relative install detected');
}

const rea = newestReaCache();
line(Boolean(rea), 'rea-agents cache (pin candidate)', rea ? 'rea-agents@' + rea : 'none cached — bare mode resolves rea-agents@latest via npx');

console.log(failures ? `doctor: ${failures} item(s) need attention` : 'doctor: all detected items present');
process.exitCode = failures ? 1 : 0;
