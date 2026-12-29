'use strict';

const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const PACKAGE_DIR = path.join(__dirname, '..');
const REPO_DIR = path.join(PACKAGE_DIR, '..', '..');
const SRC_ENTRY = path.join(PACKAGE_DIR, 'hand-shim.cjs');
const BASENAME = 'hand-shim.cjs';
const FIXTURES = path.join(__dirname, 'fixtures');
const OFFLINE = path.join(FIXTURES, 'offline.js');
const NAME = 'hand-mcp';
const TIMEOUT_MS = 30000;
const RESOLVED = (version) => new RegExp('pinned: ' + NAME + '@' + version.replace(/\./g, '\\.') + ' ');
const BARE = (version) => new RegExp('bare: ' + NAME + '@' + version.replace(/\./g, '\\.') + ' \\(registry checked\\)');

function temporary(t, prefix) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  return dir;
}

// Reproduces the deployed _shared layout: the shared launcher and the entry next to it.
function deploy(t) {
  const dir = temporary(t, 'shim-flat-');
  fs.copyFileSync(path.join(REPO_DIR, 'internal', 'mcp-latest.cjs'), path.join(dir, 'mcp-latest.cjs'));
  const entry = path.join(dir, BASENAME);
  fs.copyFileSync(SRC_ENTRY, entry);
  return { dir, entry };
}

function materialise(root, version) {
  const pkg = path.join(root, NAME, version, 'node_modules', NAME);
  fs.mkdirSync(pkg, { recursive: true });
  fs.writeFileSync(path.join(pkg, 'package.json'), JSON.stringify({ name: NAME, version, bin: { [NAME]: 'bin.js' } }));
  fs.copyFileSync(path.join(FIXTURES, 'bin.js'), path.join(pkg, 'bin.js'));
}

function store(t, versions) {
  const root = temporary(t, 'shim-store-');
  for (const version of versions) materialise(root, version);
  return root;
}

function run(t, entry, args, { root, cwd = path.dirname(entry), fetchMode = 'throw' }) {
  const log = path.join(temporary(t, 'shim-log-'), 'installs.log');
  const result = spawnSync(process.execPath, [entry, ...args], {
    cwd,
    encoding: 'utf8',
    timeout: TIMEOUT_MS,
    env: {
      ...process.env,
      AGENT_MCP_LATEST_DIR: root,
      SHIM_TEST_NAME: NAME,
      SHIM_TEST_LATEST_VERSION: '9.9.9',
      SHIM_TEST_INSTALL_LOG: log,
      SHIM_TEST_FETCH: fetchMode,
      NODE_OPTIONS: ['--require ' + OFFLINE, process.env.NODE_OPTIONS || ''].join(' ').trim(),
    },
  });
  result.installs = fs.existsSync(log) ? fs.readFileSync(log, 'utf8').split('\n').filter(Boolean) : [];
  return result;
}

test('pinned uses the highest installed version, strips every @pin and never reaches the network', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3', '1.9.9', '1.10.0']);
  const result = run(t, entry, ['--flag', 'hello', '@pin'], { root });
  assert.equal(result.signal, null);
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['--flag', 'hello']) + '\n', 'stdout carries only the child output, with no @pin');
  assert.match(result.stderr, RESOLVED('1.10.0'));
  assert.match(result.stderr, /\(update check skipped\)/);
  assert.deepEqual(result.installs, [], 'a warm pin must not run npm');
});

test('a prerelease sorts below its release', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['2.0.0-rc.1', '2.0.0']);
  const result = run(t, entry, ['@pin'], { root });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify([]) + '\n');
  assert.match(result.stderr, RESOLVED('2.0.0'));
});

test('pinned cold start installs once, reports it, and still runs the child', (t) => {
  const { entry } = deploy(t);
  const root = temporary(t, 'shim-cold-');
  const result = run(t, entry, ['@pin', 'x'], { root, fetchMode: 'meta' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['x']) + '\n');
  assert.deepEqual(result.installs, [NAME + '@9.9.9'], 'exactly one install');
  assert.match(result.stderr, RESOLVED('9.9.9'));
  assert.match(result.stderr, /\(installed on first use; update check skipped\)/);
  assert.ok(fs.existsSync(path.join(root, NAME, '9.9.9', 'node_modules', NAME, 'bin.js')));
});

test('bare mode still resolves latest and installs it', (t) => {
  const { entry } = deploy(t);
  const root = temporary(t, 'shim-bare-');
  const result = run(t, entry, ['--flag', 'hello'], { root, fetchMode: 'meta' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['--flag', 'hello']) + '\n');
  assert.deepEqual(result.installs, [NAME + '@9.9.9']);
  assert.match(result.stderr, BARE('9.9.9'));
  assert.doesNotMatch(result.stderr, /pinned:/);
});

test('word pin is pinned mode: highest installed, no network, token stripped', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3', '1.9.9', '1.10.0']);
  const result = run(t, entry, ['--flag', 'hello', 'pin'], { root });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['--flag', 'hello']) + '\n');
  assert.match(result.stderr, RESOLVED('1.10.0'));
  assert.match(result.stderr, /\(update check skipped\)/);
  assert.deepEqual(result.installs, [], 'a warm pin must not run npm');
});

test('repeated pin tokens are tolerated and every mode token is stripped', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3']);
  const result = run(t, entry, ['a', 'pin', '@pin', 'pin', 'b'], { root });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['a', 'b']) + '\n');
  assert.match(result.stderr, RESOLVED('1.2.3'));
});

test('word bare freezes to the installed copy: no registry check, no install', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3']);
  const result = run(t, entry, ['bare', '--flag', 'hello'], { root, fetchMode: 'meta' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['--flag', 'hello']) + '\n', 'bare is stripped');
  assert.deepEqual(result.installs, [], 'bare must not install');
  assert.match(result.stderr, /bare: hand-mcp@1\.2\.3 \(installed; update check skipped\)/);
  assert.doesNotMatch(result.stderr, /registry checked/);
});

test('bare with an empty store fails without check or install', (t) => {
  const { entry } = deploy(t);
  const root = temporary(t, 'shim-bare-empty-');
  const result = run(t, entry, ['bare'], { root, fetchMode: 'meta' });
  assert.equal(result.status, 1);
  assert.equal(result.stdout, '');
  assert.match(result.stderr, /bare mode needs an installed copy/);
  assert.deepEqual(result.installs, [], 'bare must not install on a cold store');
});

test('launcher forwards bare as bare only, in file form and node -e form', (t) => {
  const { dir } = deploy(t);
  const launch = path.join(dir, 'hand-launch.cjs');
  fs.copyFileSync(path.join(REPO_DIR, 'internal', 'hand-launch.cjs'), launch);
  const root = store(t, ['1.2.3']);
  const fileRun = run(t, launch, ['bare'], { root });
  assert.equal(fileRun.status, 0, fileRun.stderr);
  assert.equal(fileRun.stdout, JSON.stringify([]) + '\n', 'no launcher self-path reaches the child');
  assert.match(fileRun.stderr, /bare: hand-mcp@1\.2\.3 \(installed; update check skipped\)/);
  const log = path.join(temporary(t, 'shim-log-'), 'installs.log');
  const eRun = spawnSync(process.execPath, ['-e', `require(${JSON.stringify(launch)})`, 'bare'], {
    cwd: dir,
    encoding: 'utf8',
    timeout: TIMEOUT_MS,
    env: {
      ...process.env,
      AGENT_MCP_LATEST_DIR: root,
      SHIM_TEST_NAME: NAME,
      SHIM_TEST_LATEST_VERSION: '9.9.9',
      SHIM_TEST_INSTALL_LOG: log,
      SHIM_TEST_FETCH: 'throw',
      NODE_OPTIONS: ['--require ' + OFFLINE, process.env.NODE_OPTIONS || ''].join(' ').trim(),
    },
  });
  assert.equal(eRun.status, 0, eRun.stderr);
  assert.equal(eRun.stdout, JSON.stringify([]) + '\n', 'node -e form forwards bare only');
  assert.match(eRun.stderr, /bare: hand-mcp@1\.2\.3 \(installed; update check skipped\)/);
});

test('pin and bare together fail with a conflict error and run nothing', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3']);
  const result = run(t, entry, ['pin', 'bare'], { root });
  assert.equal(result.status, 1);
  assert.equal(result.stdout, '');
  assert.equal(result.stderr, 'hand-shim: conflicting mode tokens: pin and bare\n');
  assert.deepEqual(result.installs, []);
});

test('near-miss mode tokens are forwarded untouched', (t) => {
  const { entry } = deploy(t);
  const root = temporary(t, 'shim-near-');
  const args = ['--pin', 'pinner', '@PIN', 'x@pin', 'bare '];
  const result = run(t, entry, args, { root, fetchMode: 'meta' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(args) + '\n');
  assert.match(result.stderr, BARE('9.9.9'));
});

test('a token that merely contains @pin is not pinned mode', (t) => {
  const { entry } = deploy(t);
  const root = temporary(t, 'shim-tag-');
  const result = run(t, entry, ['--tag=@pin', 'hello'], { root, fetchMode: 'meta' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['--tag=@pin', 'hello']) + '\n', 'the token is forwarded untouched');
  assert.deepEqual(result.installs, [NAME + '@9.9.9'], 'bare mode fetched and installed');
  assert.doesNotMatch(result.stderr, /pinned:/);
});

test('the flat _shared copy runs from a directory holding only the two files', (t) => {
  const { dir, entry } = deploy(t);
  assert.deepEqual(fs.readdirSync(dir).sort(), [BASENAME, 'mcp-latest.cjs'].sort());
  const root = store(t, ['1.2.3']);
  const result = run(t, path.join(dir, BASENAME), ['a', '@pin', '@pin', 'b'], { root, cwd: dir });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['a', 'b']) + '\n', 'every @pin token is stripped');
  assert.match(result.stderr, RESOLVED('1.2.3'));
  assert.match(result.stderr, /\(update check skipped\)/);
});
test('bare falls back to the newest installed version when the registry is unreachable', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3']);
  const result = run(t, entry, ['hello'], { root, fetchMode: 'throw' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['hello']) + '\n');
  assert.match(result.stderr, /bare: registry unavailable .*using installed hand-mcp@1\.2\.3 \(fallback\)/);
  assert.deepEqual(result.installs, [], 'fallback must not run npm');
});

test('bare with an empty store and a dead registry fails with the registry error', (t) => {
  const { entry } = deploy(t);
  const root = temporary(t, 'shim-dead-');
  const result = run(t, entry, ['hello'], { root, fetchMode: 'throw' });
  assert.equal(result.status, 1);
  assert.equal(result.stdout, '');
  assert.match(result.stderr, /network used/);
});

test('a corrupt newest install never shadows a good older one', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['1.2.3', '9.9.9']);
  fs.rmSync(path.join(root, 'hand-mcp', '9.9.9', 'node_modules', 'hand-mcp', 'bin.js'));
  const result = run(t, entry, ['@pin'], { root });
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stderr, RESOLVED('1.2.3'));
});

test('bare repairs a corrupt install of the latest version instead of dead-ending', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['9.9.9']);
  fs.rmSync(path.join(root, 'hand-mcp', '9.9.9', 'node_modules', 'hand-mcp', 'bin.js'));
  const result = run(t, entry, ['hello'], { root, fetchMode: 'meta' });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(result.stdout, JSON.stringify(['hello']) + '\n');
  assert.deepEqual(result.installs, ['hand-mcp@9.9.9'], 'corrupt latest is reinstalled once');
});

// prerelease ordering is strict semver, not lexical: rc.10 > rc.2
test('prerelease identifiers compare numerically, not lexically', (t) => {
  const { entry } = deploy(t);
  const root = store(t, ['2.0.0-rc.2', '2.0.0-rc.10']);
  const result = run(t, entry, ['@pin'], { root });
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stderr, RESOLVED('2.0.0-rc.10'));
});

