'use strict';
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');

// Deploy target is configuration, not a constant of this repo: override
// with SHIMMERING_MCP_DEST or --dest <dir> for any MCP client's _shared
// (or flat) layout. Default is the OpenCode shared dir.
function destDir(argv) {
  const i = argv.indexOf('--dest');
  if (i >= 0 && argv[i + 1]) return argv[i + 1];
  if (process.env.SHIMMERING_MCP_DEST) return process.env.SHIMMERING_MCP_DEST;
  return path.join(os.homedir(), '.config', 'opencode', '_shared');
}

const dest = destDir(process.argv.slice(2));
const check = process.argv.includes('--check');
const files = [
  'internal/mcp-latest.cjs',
  'internal/hand-launch.cjs',
  'packages/donsetch-shim/donsetch-shim.cjs',
  'packages/hand-shim/hand-shim.cjs',
];
if (!check) fs.mkdirSync(dest, { recursive: true });
for (const relative of files) {
  const source = fs.readFileSync(path.join(__dirname, '..', relative));
  const target = path.join(dest, path.basename(relative));
  if (!check) {
    const tmp = target + '.tmp-' + process.pid;
    fs.writeFileSync(tmp, source);
    fs.renameSync(tmp, target);
  }
  if (!fs.existsSync(target) || !source.equals(fs.readFileSync(target))) {
    console.error(`Out of sync: ${target}`);
    process.exitCode = 1;
  } else console.log(`Matched: ${target}`);
}
