const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const zlib = require('node:zlib');
const { spawnSync } = require('node:child_process');
const { CACHE, toolPath } = require('../scripts/precomp-tool.cjs');
const { isStored } = require('../scripts/litematic-codec.cjs');

const SOURCE = path.resolve(__dirname, '..');

test('Git stores the reversible representation, checks out original bytes, and exports both old and new revisions', (t) => {
  fs.mkdirSync(CACHE, { recursive: true });
  const directory = fs.mkdtempSync(path.join(CACHE, 'git-test-'));
  const env = { ...process.env, OPENST_PRECOMP_BIN: toolPath(), GIT_CONFIG_NOSYSTEM: '1',
    GIT_CONFIG_GLOBAL: process.platform === 'win32' ? 'NUL' : '/dev/null',
    GIT_AUTHOR_NAME: 'Test', GIT_AUTHOR_EMAIL: 'test@example.invalid',
    GIT_COMMITTER_NAME: 'Test', GIT_COMMITTER_EMAIL: 'test@example.invalid' };
  for (const key of ['GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_OBJECT_DIRECTORY', 'GIT_ALTERNATE_OBJECT_DIRECTORIES']) delete env[key];
  const execute = (program, args, extra = {}) => {
    const result = spawnSync(program, args, { cwd: directory, env, windowsHide: true, ...extra });
    assert.equal(result.status, 0, result.stderr?.toString());
    return result.stdout;
  };
  const git = (...args) => execute('git', args);
  const cli = (...args) => execute(process.execPath, ['scripts/litematic-git.cjs', ...args]);
  fs.mkdirSync(path.join(directory, 'scripts'));
  for (const name of ['precomp-tool.cjs', 'litematic-codec.cjs', 'litematic-git.cjs']) {
    fs.copyFileSync(path.join(SOURCE, 'scripts', name), path.join(directory, 'scripts', name));
  }
  const nbt = Buffer.concat([Buffer.from([10, 0, 0, 8, 0, 1, 120, 0, 5]), Buffer.from('value'), Buffer.from([0])]);
  const original = zlib.gzipSync(nbt, { level: 6 });
  const relative = '中文 空格/投影 [1].litematic';
  const filename = path.join(directory, relative);
  fs.mkdirSync(path.dirname(filename));
  fs.writeFileSync(filename, original);
  git('init', '--quiet');
  git('add', '--', relative);
  git('commit', '--quiet', '-m', 'Original raw revision');
  const old = git('rev-parse', 'HEAD').toString().trim();
  cli('setup');
  fs.writeFileSync(path.join(directory, '.gitattributes'), '*.litematic filter=openst-litematic -text -merge\n');
  git('add', '--', '.gitattributes');
  git('add', '--renormalize', '--', relative);
  git('commit', '--quiet', '-m', 'Use reversible storage');
  assert.ok(isStored(git('show', `HEAD:${relative}`)));
  assert.deepEqual(fs.readFileSync(filename), original);
  fs.rmSync(filename);
  git('checkout', '--', relative);
  assert.deepEqual(fs.readFileSync(filename), original);
  assert.equal(git('status', '--porcelain', '--untracked-files=no').toString(), '');
  assert.deepEqual(cli('export', '--rev', old, '--path', relative), original);
  assert.deepEqual(cli('export', '--rev', 'HEAD', '--path', relative), original);
  cli('export', '--rev', 'HEAD', '--path', relative, '--output', 'saved version.litematic');
  assert.deepEqual(fs.readFileSync(path.join(directory, 'saved version.litematic')), original);
  const overwrite = spawnSync(process.execPath,
    ['scripts/litematic-git.cjs', 'export', '--rev', 'HEAD', '--path', relative, '--output', 'saved version.litematic'],
    { cwd: directory, env, windowsHide: true });
  assert.notEqual(overwrite.status, 0);
  assert.deepEqual(fs.readFileSync(path.join(directory, 'saved version.litematic')), original);
  assert.equal(git('config', '--local', '--get', 'filter.openst-litematic.required').toString().trim(), 'true');

  // A checkout without configuration receives stored bytes, exactly like GitHub raw.
  git('config', '--local', '--remove-section', 'filter.openst-litematic');
  fs.rmSync(filename);
  git('checkout', '--', relative);
  assert.ok(isStored(fs.readFileSync(filename)));
  cli('restore');
  assert.deepEqual(fs.readFileSync(filename), original);
  cli('setup');

  fs.writeFileSync(filename, zlib.gzipSync(Buffer.concat([nbt, Buffer.alloc(20)])));
  const failed = spawnSync('git', ['add', '--', relative], { cwd: directory,
    env: { ...env, OPENST_PRECOMP_BIN: path.join(directory, 'missing-tool') }, windowsHide: true });
  assert.notEqual(failed.status, 0);
  assert.ok(isStored(git('show', `:${relative}`)));
  t.after(() => {
    assert.equal(path.dirname(fs.realpathSync(directory)), fs.realpathSync(CACHE));
    fs.rmSync(directory, { recursive: true, force: true, maxRetries: 3 });
  });
});
