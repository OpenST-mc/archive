const test = require('node:test');
const assert = require('node:assert/strict');
const zlib = require('node:zlib');
const { encode, decode, isStored, HEADER_SIZE } = require('../scripts/litematic-codec.cjs');
const { digest } = require('../scripts/precomp-tool.cjs');
const golden = require('./fixtures/litematic-golden.json');

function fixture() {
  // A named NBT root containing a byte-array payload, not a random gzip stream.
  const array = Buffer.alloc(2048, 7);
  const size = Buffer.alloc(4);
  size.writeInt32BE(array.length);
  const nbt = Buffer.concat([Buffer.from([10, 0, 0, 7, 0, 1, 120]), size, array, Buffer.from([0])]);
  return zlib.gzipSync(nbt, { level: 6, mtime: 123 });
}

test('matches the frozen storage bytes across platforms and restores the published format', () => {
  const original = Buffer.from(golden.original, 'base64');
  const stored = Buffer.from(golden.stored, 'base64');
  assert.deepEqual(decode(stored), original);
  assert.equal(digest(encode(original)), golden.storedSha256);
});

test('preserves original gzip bytes and produces a deterministic, idempotent stored representation', () => {
  const original = fixture();
  const first = encode(original);
  assert.ok(isStored(first));
  assert.deepEqual(decode(first), original);
  assert.deepEqual(encode(original), first);
  assert.deepEqual(encode(first), first);
  assert.deepEqual(decode(original), original);
  assert.deepEqual(decode(decode(first)), original);
});

test('keeps the existing ZIP exception unchanged', () => {
  const zip = Buffer.from('504b030414000000776f726c642d61726368697665', 'hex');
  assert.deepEqual(encode(zip), zip);
  assert.deepEqual(decode(zip), zip);
});

test('rejects truncated headers, incorrect length, incorrect digest and damaged PCF', () => {
  const stored = encode(fixture());
  assert.throws(() => decode(stored.subarray(0, HEADER_SIZE)), /截断/);
  const length = Buffer.from(stored);
  length.writeBigUInt64BE(1n, 8);
  assert.throws(() => decode(length), /不匹配/);
  const digest = Buffer.from(stored);
  digest[16] ^= 1;
  assert.throws(() => decode(digest), /不匹配/);
  const broken = Buffer.from(stored);
  broken.fill(0, HEADER_SIZE);
  assert.throws(() => decode(broken));
});

test('rejects unrelated files and gzip data that is not NBT', () => {
  assert.throws(() => encode(Buffer.from('not a schematic')), /仅支持/);
  assert.throws(() => decode(Buffer.from('not a schematic')), /不支持/);
  assert.throws(() => encode(zlib.gzipSync(Buffer.from('not NBT'))), /NBT/);
});
