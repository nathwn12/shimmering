'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawn } = require('node:child_process');

const PIN = '@pin';
const REGISTRY = (process.env.AGENT_MCP_REGISTRY || 'https://registry.npmjs.org').replace(/\/+$/, '');
const INSTALL_TIMEOUT_MS = 120000;
const SEMVER = /^\d+\.\d+\.\d+(?:-[\w.-]+)?$/;

function storeRoot() {
  if (process.env.AGENT_MCP_LATEST_DIR) return process.env.AGENT_MCP_LATEST_DIR;
  if (process.env.LOCALAPPDATA) return path.join(process.env.LOCALAPPDATA, 'Programs', 'agent-mcp-latest');
  if (process.env.XDG_DATA_HOME) return path.join(process.env.XDG_DATA_HOME, 'agent-mcp-latest');
  return path.join(os.homedir(), '.local', 'share', 'agent-mcp-latest');
}

function compare(a, b) {
  const parse = (v) => {
    const dash = v.indexOf('-');
    return {
      core: (dash < 0 ? v : v.slice(0, dash)).split('.').map(Number),
      pre: dash < 0 ? [] : v.slice(dash + 1).split('.'),
    };
  };
  const x = parse(a);
  const y = parse(b);
  for (let i = 0; i < 3; i += 1) if (x.core[i] !== y.core[i]) return x.core[i] - y.core[i];
  if (x.pre.length === 0 && y.pre.length === 0) return 0;
  if (x.pre.length === 0) return 1;
  if (y.pre.length === 0) return -1;
  const width = Math.max(x.pre.length, y.pre.length);
  for (let i = 0; i < width; i += 1) {
    if (i >= x.pre.length) return -1;
    if (i >= y.pre.length) return 1;
    const aNum = /^\d+$/.test(x.pre[i]);
    const bNum = /^\d+$/.test(y.pre[i]);
    if (aNum && bNum) {
      if (Number(x.pre[i]) !== Number(y.pre[i])) return Number(x.pre[i]) - Number(y.pre[i]);
    } else if (aNum !== bNum) return aNum ? -1 : 1;
    else if (x.pre[i] !== y.pre[i]) return x.pre[i] < y.pre[i] ? -1 : 1;
  }
  return 0;
}

// Highest installed version that is actually runnable. A corrupt or
// partial directory never shadows a good older install: it is skipped
// here and repaired by ensure() when that version is (re)installed.
function installed(root, name) {
  let entries;
  try { entries = fs.readdirSync(root, { withFileTypes: true }); } catch { return null; }
  const versions = entries
    .filter(item => item.isDirectory() && SEMVER.test(item.name))
    .map(item => item.name)
    .sort(compare)
    .reverse();
  if (!name) return versions[0] || null;
  for (const version of versions) {
    try { entry(path.join(root, version), name, version); return version; } catch { /* corrupt: try older */ }
  }
  return null;
}

async function latest(name) {
  const response = await fetch(`${REGISTRY}/${name}/latest`, { signal: AbortSignal.timeout(8000) });
  if (!response.ok) throw Error(`${name}: npm HTTP ${response.status}`);
  const meta = await response.json();
  if (meta.name !== name || !SEMVER.test(meta.version)) throw Error('Invalid npm metadata');
  return meta.version;
}

function entry(dir, name, version) {
  const pkg = path.join(dir, 'node_modules', name);
  const info = JSON.parse(fs.readFileSync(path.join(pkg, 'package.json'), 'utf8'));
  const file = path.join(pkg, typeof info.bin === 'string' ? info.bin : info.bin[name]);
  if (info.name !== name || info.version !== version || !fs.existsSync(file)) throw Error(`Invalid install: ${pkg}`);
  return file;
}

function validInstall(dest, name, version) {
  if (!fs.existsSync(dest)) return false;
  try { entry(dest, name, version); return true; } catch { return false; }
}

function ensure(name, root, version) {
  const dest = path.join(root, version);
  if (validInstall(dest, name, version)) return dest;
  fs.mkdirSync(root, { recursive: true });
  const stage = fs.mkdtempSync(path.join(root, '.install-'));
  try {
    const npm = path.join(path.dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js');
    execFileSync(process.execPath, [npm, 'install', '--prefix', stage, '--registry', REGISTRY,
      '--no-save', '--no-package-lock', '--no-audit', '--no-fund', `${name}@${version}`],
      { stdio: ['ignore', 2, 2], windowsHide: true, timeout: INSTALL_TIMEOUT_MS });
    entry(stage, name, version);
    try { fs.renameSync(stage, dest); }
    catch {
      // A racing winner may have installed dest while we worked: never
      // delete a valid install — discard our stage (finally) and keep it.
      if (validInstall(dest, name, version)) return dest;
      // A corrupt/partial install already occupies dest; the staged
      // copy is validated, so replace it wholesale.
      fs.rmSync(dest, { recursive: true, force: true });
      fs.renameSync(stage, dest);
    }
  } finally {
    fs.rmSync(stage, { recursive: true, force: true });
  }
  return dest;
}

// No mode token (the default) always resolves registry latest on every
// launch, installing it if newer, falling back to the newest installed
// version when the registry or the install itself fails. The `bare` token
// freezes to what is currently installed: no registry check, no install.
// `pin` (alias `@pin`) remains as a soft lock alias: highest installed
// version, installing latest once on a cold store.
function mode(argv) {
  let pinned = false;
  let bare = false;
  const args = [];
  for (const token of argv) {
    if (token === PIN || token === 'pin') pinned = true;
    else if (token === 'bare') bare = true;
    else args.push(token);
  }
  if (pinned && bare) {
    throw Error(`${path.parse(process.argv[1] || '').name}: conflicting mode tokens: pin and bare`);
  }
  return { pinned: pinned || bare, bare, args };
}

function spawnChild(file, args) {
  const child = spawn(process.execPath, [file, ...args], { stdio: 'inherit', windowsHide: true });
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.once(signal, () => child.kill(signal));
  child.on('error', err => { console.error(err.message); process.exitCode = 1; });
  child.on('exit', code => process.exit(code ?? 1));
}

module.exports = async function launch(name) {
  const { pinned, bare, args } = mode(process.argv.slice(2));
  const root = path.join(storeRoot(), name);
  if (!pinned) {
    let version;
    try {
      version = await latest(name);
    } catch (err) {
      const fallback = installed(root, name);
      if (!fallback) throw err;
      console.error(`bare: registry unavailable (${err.message}); using installed ${name}@${fallback} (fallback)`);
      return spawnChild(entry(ensure(name, root, fallback), name, fallback), args);
    }
    let dir;
    try {
      dir = ensure(name, root, version);
    } catch (err) {
      const fallback = installed(root, name);
      if (!fallback || fallback === version) throw err;
      console.error(`bare: install of ${name}@${version} failed (${err.message}); using installed ${name}@${fallback} (fallback)`);
      dir = ensure(name, root, fallback);
      version = fallback;
    }
    console.error(`bare: ${name}@${version} (registry checked)`);
    return spawnChild(entry(dir, name, version), args);
  }
  const cached = installed(root, name);
  if (bare && !cached) {
    throw Error(`${name}: bare mode needs an installed copy at ${path.join(root)}; nothing installed (no check, no install)`);
  }
  const version = cached || await latest(name);
  const dir = ensure(name, root, version);
  console.error(bare
    ? `bare: ${name}@${version} (installed; update check skipped)`
    : cached
      ? `pinned: ${name}@${version} (update check skipped)`
      : `pinned: ${name}@${version} (installed on first use; update check skipped)`);
  return spawnChild(entry(dir, name, version), args);
};

module.exports.storeRoot = storeRoot;
module.exports.installed = installed;
module.exports.compare = compare;
module.exports.entry = entry;
module.exports.validInstall = validInstall;
