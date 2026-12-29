'use strict';
const { spawn } = require('node:child_process');
const path = require('node:path');
const shim = path.join(__dirname, 'hand-shim.cjs');
// node -e require(...) form: argv[1] is the first caller argument.
// File form (node hand-launch.cjs ...): argv[1] is this file; drop it so
// the shim never receives the launcher's own path.
const selfPath = path.resolve(__filename);
const invokedAsFile = process.argv[1] && path.resolve(process.argv[1]) === selfPath;
const forwarded = invokedAsFile ? process.argv.slice(2) : process.argv.slice(1);
const child = spawn(process.execPath, [shim, ...forwarded], { stdio: 'inherit' });
child.on('exit', (code, signal) => process.exit(code === null ? (signal ? 1 : 0) : code));
child.on('error', (err) => { console.error('hand-launch: ' + err.message); process.exit(1); });
