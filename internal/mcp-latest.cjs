'use strict';
const fs = require('node:fs');
const path = require('node:path');
const { execFileSync, spawn } = require('node:child_process');

module.exports = async function launch(name) {
  const registry = 'https://registry.npmjs.org';
  const response = await fetch(`${registry}/${name}/latest`, { signal: AbortSignal.timeout(8000) });
  if (!response.ok) throw Error(`${name}: npm HTTP ${response.status}`);
  const meta = await response.json();
  const version = meta.version;
  if (meta.name !== name || !/^\d+\.\d+\.\d+(?:-[\w.-]+)?$/.test(version)) throw Error('Invalid npm metadata');
  const root = path.join(process.env.LOCALAPPDATA, 'Programs', 'agent-mcp-latest', name);
  const dest = path.join(root, version);
  function entry(dir) {
    const pkg = path.join(dir, 'node_modules', name);
    const info = JSON.parse(fs.readFileSync(path.join(pkg, 'package.json'), 'utf8'));
    const file = path.join(pkg, typeof info.bin === 'string' ? info.bin : info.bin[name]);
    if (info.name !== name || info.version !== version || !fs.existsSync(file)) throw Error(`Invalid install: ${pkg}`);
    return file;
  }
  if (!fs.existsSync(dest)) {
    fs.mkdirSync(root, { recursive: true });
    const stage = fs.mkdtempSync(path.join(root, '.install-'));
    try {
      const npm = path.join(path.dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js');
      execFileSync(process.execPath, [npm, 'install', '--prefix', stage, '--registry', registry,
        '--no-save', '--no-package-lock', '--no-audit', '--no-fund', `${name}@${version}`],
        { stdio: ['ignore', 2, 2], windowsHide: true });
      entry(stage);
      try { fs.renameSync(stage, dest); }
      catch (err) { if (!fs.existsSync(dest)) throw err; }
    } finally {
      fs.rmSync(stage, { recursive: true, force: true });
    }
  }
  const child = spawn(process.execPath, [entry(dest), ...process.argv.slice(2)], { stdio: 'inherit', windowsHide: true });
  for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.once(signal, () => child.kill(signal));
  child.on('error', err => { console.error(err.message); process.exitCode = 1; });
  child.on('exit', code => process.exit(code ?? 1));
};
