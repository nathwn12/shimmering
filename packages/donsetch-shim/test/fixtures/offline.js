'use strict';
const fs = require('node:fs');
const path = require('node:path');
const childProcess = require('node:child_process');

if (path.basename(process.argv[1] || '') !== 'bin.js') {
  const mode = process.env.SHIM_TEST_FETCH || 'throw';
  const name = process.env.SHIM_TEST_NAME;
  globalThis.fetch = async (url) => {
    if (mode === 'throw') throw new Error('network used: ' + url);
    if (!String(url).endsWith('/' + name + '/latest')) throw new Error('unexpected registry url: ' + url);
    return {
      ok: true,
      status: 200,
      json: async () => ({ name, version: process.env.SHIM_TEST_LATEST_VERSION }),
    };
  };

  const execFileSync = childProcess.execFileSync;
  childProcess.execFileSync = function (file, args) {
    const list = Array.isArray(args) ? args : [];
    if (!list.includes('install')) return execFileSync.apply(this, arguments);
    const prefix = list[list.indexOf('--prefix') + 1];
    const spec = list[list.length - 1];
    const cut = spec.lastIndexOf('@');
    const name = spec.slice(0, cut);
    const version = spec.slice(cut + 1);
    const pkg = path.join(prefix, 'node_modules', name);
    fs.mkdirSync(pkg, { recursive: true });
    fs.writeFileSync(path.join(pkg, 'package.json'), JSON.stringify({ name, version, bin: { [name]: 'bin.js' } }));
    fs.copyFileSync(path.join(__dirname, 'bin.js'), path.join(pkg, 'bin.js'));
    if (process.env.SHIM_TEST_INSTALL_LOG) fs.appendFileSync(process.env.SHIM_TEST_INSTALL_LOG, spec + '\n');
    return Buffer.alloc(0);
  };
}