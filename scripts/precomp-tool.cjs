const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const zlib = require('node:zlib');

const CACHE = path.resolve(__dirname, '../.cache/litematic');
const VERSION = '0.4.7';
const RELEASE = `https://github.com/schnaader/precomp-cpp/releases/download/v${VERSION}/precomp.zip`;
const ARCHIVE_SHA256 = 'fcd308310135cdc1ae25b45288bcc5201f9cabf5a9e707cfb33b0f99c548de0b';
const PLATFORMS = {
  win32: { member: 'windows/precomp.exe', name: 'precomp.exe', sha256: 'aabca1ee4eebc1e6ddcee5cb0b654c1c82c26daa1dbcb63f6e5279852826515d' },
  linux: { member: 'linux/precomp', name: 'precomp', sha256: '6a5289ba81ea658e8e7984bf32791635f53b8e7cee4aafc26b853c7cd5b018f8' },
};

function digest(data) {
  return crypto.createHash('sha256').update(data).digest('hex');
}

function platformInfo() {
  const info = PLATFORMS[process.platform];
  if (!info || process.arch !== 'x64') throw new Error('自动安装仅支持 Windows/Linux x64；其他平台请设置 OPENST_PRECOMP_BIN 指向自行构建的 Precomp 0.4.7。');
  return info;
}

function toolPath() {
  if (process.env.OPENST_PRECOMP_BIN) {
    const filename = path.resolve(process.env.OPENST_PRECOMP_BIN);
    if (!fs.statSync(filename).isFile()) throw new Error('OPENST_PRECOMP_BIN 不是可执行文件路径。');
    return filename;
  }
  const info = platformInfo();
  const filename = path.join(CACHE, `precomp-${VERSION}`, info.name);
  if (!fs.existsSync(filename)) throw new Error('缺少 Precomp；请先运行 npm run litematic:setup。');
  if (digest(fs.readFileSync(filename)) !== info.sha256) throw new Error('Precomp 可执行文件校验失败，请重新安装。');
  return filename;
}

// Read one whitelisted member from the pinned ZIP, without extracting archive paths.
function zipMember(archive, wanted) {
  let end = archive.length - 22;
  while (end >= Math.max(0, archive.length - 65557) && archive.readUInt32LE(end) !== 0x06054b50) end--;
  if (end < 0 || archive.readUInt32LE(end) !== 0x06054b50) throw new Error('无效的 Precomp ZIP。');
  const count = archive.readUInt16LE(end + 10);
  let offset = archive.readUInt32LE(end + 16);
  for (let i = 0; i < count; i++) {
    if (archive.readUInt32LE(offset) !== 0x02014b50) throw new Error('无效的 ZIP 目录。');
    const method = archive.readUInt16LE(offset + 10);
    const compressed = archive.readUInt32LE(offset + 20);
    const size = archive.readUInt32LE(offset + 24);
    const nameSize = archive.readUInt16LE(offset + 28);
    const extraSize = archive.readUInt16LE(offset + 30);
    const commentSize = archive.readUInt16LE(offset + 32);
    const local = archive.readUInt32LE(offset + 42);
    const name = archive.toString('utf8', offset + 46, offset + 46 + nameSize);
    if (name === wanted) {
      if (archive.readUInt32LE(local) !== 0x04034b50) throw new Error('无效的 ZIP 文件头。');
      const start = local + 30 + archive.readUInt16LE(local + 26) + archive.readUInt16LE(local + 28);
      const packed = archive.subarray(start, start + compressed);
      const data = method === 0 ? packed : method === 8 ? zlib.inflateRawSync(packed) : null;
      if (!data || data.length !== size) throw new Error('不支持或损坏的 ZIP 条目。');
      return data;
    }
    offset += 46 + nameSize + extraSize + commentSize;
  }
  throw new Error(`发布包缺少 ${wanted}。`);
}

async function installTool({ archivePath } = {}) {
  if (process.env.OPENST_PRECOMP_BIN) return toolPath();
  const info = platformInfo();
  const cached = path.join(CACHE, `precomp-${VERSION}`, info.name);
  if (!archivePath && fs.existsSync(cached) && digest(fs.readFileSync(cached)) === info.sha256) return cached;
  let archive;
  if (archivePath) {
    archive = fs.readFileSync(archivePath);
  } else {
    const response = await fetch(RELEASE, { signal: AbortSignal.timeout(60000) });
    if (!response.ok) throw new Error(`Precomp 下载失败：HTTP ${response.status}`);
    archive = Buffer.from(await response.arrayBuffer());
  }
  if (digest(archive) !== ARCHIVE_SHA256) throw new Error('Precomp 发布包 SHA-256 不匹配。');
  const executable = zipMember(archive, info.member);
  if (digest(executable) !== info.sha256) throw new Error('Precomp 条目 SHA-256 不匹配。');
  const directory = path.join(CACHE, `precomp-${VERSION}`);
  fs.mkdirSync(directory, { recursive: true });
  const filename = path.join(directory, info.name);
  fs.writeFileSync(filename, executable, { mode: 0o755 });
  fs.chmodSync(filename, 0o755);
  return filename;
}

module.exports = { CACHE, VERSION, digest, toolPath, installTool };

if (require.main === module) {
  const index = process.argv.indexOf('--archive');
  installTool({ archivePath: index < 0 ? undefined : process.argv[index + 1] })
    .then((filename) => console.log(`Precomp ${VERSION}: ${filename}`))
    .catch((error) => { console.error(error.message); process.exitCode = 1; });
}
