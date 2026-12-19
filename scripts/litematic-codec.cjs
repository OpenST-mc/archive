const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const zlib = require('node:zlib');
const { spawnSync } = require('node:child_process');
const { CACHE, VERSION, toolPath } = require('./precomp-tool.cjs');

const MAGIC = Buffer.from('OSTLTM01');
const HEADER_SIZE = 48;
const MAX_FILE_SIZE = 128 * 1024 * 1024;
const MAX_NBT_SIZE = 256 * 1024 * 1024;

function checksum(data) {
  return crypto.createHash('sha256').update(data).digest();
}

function isStored(data) {
  return data.length >= MAGIC.length && data.subarray(0, MAGIC.length).equals(MAGIC);
}

function isGzip(data) {
  return data.length >= 3 && data[0] === 0x1f && data[1] === 0x8b && data[2] === 8;
}

function isZip(data) {
  return data.length >= 4 && ['504b0304', '504b0506', '504b0708'].includes(data.subarray(0, 4).toString('hex'));
}

function checkSize(data) {
  if (data.length > MAX_FILE_SIZE) throw new Error('投影文件超过 128 MiB 处理上限。');
}

function withTemporaryDirectory(callback) {
  fs.mkdirSync(CACHE, { recursive: true });
  const directory = fs.mkdtempSync(path.join(CACHE, 'tmp-'));
  try {
    return callback(directory);
  } finally {
    if (path.dirname(fs.realpathSync(directory)) !== fs.realpathSync(CACHE)) throw new Error('拒绝清理缓存目录之外的路径。');
    fs.rmSync(directory, { recursive: true, force: true, maxRetries: 3 });
  }
}

function precomp(directory, args) {
  const result = spawnSync(toolPath(), args, {
    cwd: directory, timeout: 120000, maxBuffer: 1024 * 1024, windowsHide: true,
  });
  if (result.error) throw new Error(`Precomp 执行失败：${result.error.message}`);
  if (result.status !== 0) {
    throw new Error(`Precomp 失败（${result.status}）：${Buffer.concat([result.stdout, result.stderr]).toString('utf8').slice(-2000)}`);
  }
  if (!result.stdout.toString('utf8').includes(`Precomp v${VERSION}`)) throw new Error(`需要 Precomp ${VERSION}。`);
}

function restorePcf(directory, pcf) {
  fs.writeFileSync(path.join(directory, 'input.pcf'), pcf);
  precomp(directory, ['-r', '-orestored.litematic', 'input.pcf']);
  const filename = path.join(directory, 'restored.litematic');
  if (fs.statSync(filename).size > MAX_FILE_SIZE) throw new Error('还原文件超过处理上限。');
  return fs.readFileSync(filename);
}

function decode(data) {
  checkSize(data);
  if (!isStored(data)) {
    if (!isGzip(data) && !isZip(data)) throw new Error('不支持的投影格式；需要 gzip、ZIP 或 OSTLTM01。');
    return data;
  }
  if (data.length <= HEADER_SIZE) throw new Error('投影存储头或 PCF 载荷被截断。');
  const length = data.readBigUInt64BE(8);
  if (length === 0n || length > BigInt(MAX_FILE_SIZE)) throw new Error('投影原始长度无效。');
  return withTemporaryDirectory((directory) => {
    const restored = restorePcf(directory, data.subarray(HEADER_SIZE));
    if (BigInt(restored.length) !== length || !checksum(restored).equals(data.subarray(16, 48))) {
      throw new Error('投影还原长度或 SHA-256 不匹配。');
    }
    if (!isGzip(restored)) throw new Error('存储载荷没有还原为 gzip 投影。');
    return restored;
  });
}

function encode(data) {
  checkSize(data);
  if (isStored(data)) {
    decode(data);
    return data;
  }
  // One existing .litematic is actually a world ZIP. Preserve it byte for byte.
  if (isZip(data)) return data;
  if (!isGzip(data)) throw new Error('仅支持预处理 gzip 投影；ZIP 存档原样保留。');
  const nbt = zlib.gunzipSync(data, { maxOutputLength: MAX_NBT_SIZE });
  if (nbt[0] !== 10) throw new Error('gzip 内容不是 NBT 根复合标签。');
  return withTemporaryDirectory((directory) => {
    fs.writeFileSync(path.join(directory, 'input.litematic'), data);
    precomp(directory, ['-cn', '-t+g', '-d0', '-pfverify+', '-oconverted.pcf', 'input.litematic']);
    const pcf = fs.readFileSync(path.join(directory, 'converted.pcf'));
    // Verify the exact original bytes before allowing a representation into Git.
    if (!restorePcf(directory, pcf).equals(data)) throw new Error('预处理逐字节还原验证失败。');
    const header = Buffer.alloc(HEADER_SIZE);
    MAGIC.copy(header);
    header.writeBigUInt64BE(BigInt(data.length), 8);
    checksum(data).copy(header, 16);
    const stored = Buffer.concat([header, pcf]);
    checkSize(stored);
    return stored;
  });
}

module.exports = { encode, decode, isStored, MAGIC, HEADER_SIZE };
