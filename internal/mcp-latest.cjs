'use strict';
const fs = require('node:fs');
const path = require('node:path');
const { execFileSync, spawn } = require('node:child_process');

const PIN = '@pin';
const REGISTRY = 'https://registry.npmjs.org';
const SEMVER = /^\d+\.\d+\.\d+(?:-[\w.-]+)?$/;

function storeRoot() {
  return process.env.AGENT_MCP_LATEST_DIR || path.join(process.env.LOCALAPPDATA, 'Programs', 'agent-mcp-latest');
}

function parse(value) {
  const dash = value.indexOf('-');
  const [major, minor, patch] = (dash < 0 ? value : value.slice(0, dash)).split('.').map(Number);
  return { major, minor, patch, pre: dash < 0 ? '' : value.slice(dash + 1) };
}

function compare(a, b) {
  const x = parse(a);
  const y = parse(b);
  for (const key of ['major', 'minor', 'patch']) if (x[key] !== y[key]) return x[key] - y[key];
  if (!x.pre !== !y.pre) return x.pre ? -1 : 1;
  return x.pre < y.pre ? -1 : x.pre > y.pre ? 1 : 0;
}

function installed(root) {
  let entries;
  try { entries = fs.readdirSync(root, { withFileTypes: true }); } catch { return null; }
  const versions = entries.filter(item => item.isDirectory() && SEMVER.test(item.name)).map(item => item.name);
  return versions.sort(compare).pop() || null;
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

function ensure(name, root, version) {
  const dest = path.join(root, version);
  if (fs.existsSync(dest)) return dest;
  fs.mkdirSync(root, { recursive: true });
  const stage = fs.mkdtempSync(path.join(root, '.install-'));
  try {
    const npm = path.join(path.dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js');
    execFileSync(process.execPath, [npm, 'install', '--prefix', stage, '--registry', REGISTRY,
      '--no-save', '--no-package-lock', '--no-audit', '--no-fund', `${name}@${version}`],
      { stdio: ['ignore', 2, 2], windowsHide: true });
    entry(stage, name, version);
    try { fs.renameSync(stage, dest); }
    catch (err) { if (!fs.existsSync(dest)) throw err; }
  } finally {
    fs.rmSync(stage, { recursive: true, force: true });
  }
  return dest;
}

module.exports = async function launch(name) {
  const argv = process.argv.slice(2);
  const pinned = argv.includes(PIN);
  const args = pinned ? argv.filter(token => token !== PIN) : argv;
  const root = path.join(storeRoot(), name);
  const cached = pinned ? installed(root) : null;
  const version = cached || await latest(name);
  const dir = ensure(name, root, version);
  if (pinned) console.error(cached
    ? `pinned: ${name}@${version} (update check skipped)`
    : `pinned: ${name}@${version} (installed on first use; update check skipped)`);
  const child = spawn(process.execPath, [entry(dir, name, version), ...args], { stdio: 'inherit', windowsHide: true });
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.once(signal, () => child.kill(signal));
  child.on('error', err => { console.error(err.message); process.exitCode = 1; });
  child.on('exit', code => process.exit(code ?? 1));
};