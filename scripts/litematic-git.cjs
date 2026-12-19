const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const { spawnSync } = require('node:child_process');
const { encode, decode, isStored } = require('./litematic-codec.cjs');
const { installTool, digest } = require('./precomp-tool.cjs');

const ROOT = path.resolve(__dirname, '..');
const FILTER = 'openst-litematic';

function git(args, options = {}) {
  const result = spawnSync('git', args, { cwd: ROOT, windowsHide: true, maxBuffer: 128 * 1024 * 1024, ...options });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(result.stderr.toString('utf8').trim());
  return result.stdout;
}

function litematics(directory = ROOT) {
  const result = [];
  for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
    if (entry.name.startsWith('.') || entry.name === 'node_modules') continue;
    const filename = path.join(directory, entry.name);
    if (entry.isDirectory()) result.push(...litematics(filename));
    else if (entry.isFile() && entry.name.toLowerCase().endsWith('.litematic')) result.push(filename);
  }
  return result;
}

function restoreWorkingTree() {
  let restored = 0;
  for (const filename of litematics()) {
    const data = fs.readFileSync(filename);
    const original = decode(data);
    if (!isStored(data)) continue;
    const temporary = path.join(path.dirname(filename), `.litematic-restore-${crypto.randomUUID()}`);
    let created = false;
    try {
      fs.writeFileSync(temporary, original, { flag: 'wx' });
      created = true;
      fs.renameSync(temporary, filename);
      restored++;
    } finally {
      if (created) fs.rmSync(temporary, { force: true });
    }
  }
  return restored;
}

function verifyWorkingTree() {
  let converted = 0;
  let passthrough = 0;
  for (const filename of litematics()) {
    const original = decode(fs.readFileSync(filename));
    const stored = encode(original);
    if (!decode(stored).equals(original)) throw new Error(`逐字节还原失败：${filename}`);
    if (isStored(stored)) converted++;
    else passthrough++;
  }
  return { converted, passthrough };
}

function option(args, name) {
  const index = args.indexOf(name);
  if (index < 0) return undefined;
  if (!args[index + 1] || args[index + 1].startsWith('--')) throw new Error(`${name} 缺少参数。`);
  return args[index + 1];
}

function exportRevision(revision, relative) {
  if (!revision || !relative || relative.includes('\\') || path.win32.isAbsolute(relative) || relative.startsWith('/') ||
      relative.split('/').some((part) => part === '..' || part === '.') || /[\0\r\n]/.test(relative)) {
    throw new Error('export 需要 --rev 和仓库内的 --path。');
  }
  const commit = git(['rev-parse', '--verify', '--end-of-options', `${revision}^{commit}`]).toString('utf8').trim();
  if (!/^[0-9a-f]{40,64}$/.test(commit)) throw new Error('无法解析提交。');
  return decode(git(['cat-file', 'blob', `${commit}:${relative}`]));
}

async function stdin() {
  const chunks = [];
  let total = 0;
  for await (const chunk of process.stdin) {
    total += chunk.length;
    if (total > 128 * 1024 * 1024) throw new Error('投影文件超过 128 MiB 处理上限。');
    chunks.push(chunk);
  }
  return Buffer.concat(chunks);
}

async function main(args = process.argv.slice(2)) {
  const [command] = args;
  if (command === 'clean' || command === 'smudge') {
    const data = await stdin();
    process.stdout.write(command === 'clean' ? encode(data) : decode(data));
  } else if (command === 'setup') {
    const top = git(['rev-parse', '--show-toplevel']).toString('utf8').trim();
    if (fs.realpathSync(top) !== fs.realpathSync(ROOT)) throw new Error('setup 必须运行在包含本脚本的独立 Git 工作区。');
    await installTool({ archivePath: option(args, '--archive') });
    git(['config', '--local', `filter.${FILTER}.clean`, 'node scripts/litematic-git.cjs clean']);
    git(['config', '--local', `filter.${FILTER}.smudge`, 'node scripts/litematic-git.cjs smudge']);
    git(['config', '--local', `filter.${FILTER}.required`, 'true']);
    console.log(`已安装本仓库过滤器；还原 ${restoreWorkingTree()} 个工作区投影。`);
  } else if (command === 'restore') {
    console.log(`还原 ${restoreWorkingTree()} 个工作区投影。`);
  } else if (command === 'verify') {
    const result = verifyWorkingTree();
    console.log(`逐字节验证通过：预处理 ${result.converted} 个，原样保留 ${result.passthrough} 个。`);
  } else if (command === 'export' || command === 'decode') {
    const data = command === 'export'
      ? exportRevision(option(args, '--rev'), option(args, '--path'))
      : decode(fs.readFileSync(option(args, '--input')));
    const output = option(args, '--output');
    if (output) {
      fs.writeFileSync(output, data, { flag: 'wx' });
      console.error(`已导出 ${data.length} 字节，SHA-256 ${digest(data)}`);
    } else process.stdout.write(data);
  } else {
    throw new Error('用法：litematic-git.cjs setup|restore|verify|export|decode；export 使用 --rev/--path，decode 使用 --input，可选 --output。');
  }
}

module.exports = { restoreWorkingTree, verifyWorkingTree, exportRevision };

if (require.main === module) main().catch((error) => { console.error(error.message); process.exitCode = 1; });
