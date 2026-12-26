'use strict';
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');

const dest = path.join(os.homedir(), '.config', 'opencode', '_shared');
const check = process.argv.includes('--check');
const files = [
  'internal/mcp-latest.cjs',
  'packages/donsetch-shim/donsetch-shim.cjs',
  'packages/hand-shim/hand-shim.cjs',
];
if (!check) fs.mkdirSync(dest, { recursive: true });
for (const relative of files) {
  const source = fs.readFileSync(path.join(__dirname, '..', relative));
  const target = path.join(dest, path.basename(relative));
  if (!check) fs.writeFileSync(target, source);
  if (!fs.existsSync(target) || !source.equals(fs.readFileSync(target))) {
    console.error(`Out of sync: ${target}`);
    process.exitCode = 1;
  } else console.log(`Matched: ${target}`);
}
