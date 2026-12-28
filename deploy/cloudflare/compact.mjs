import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { gzipSync } from 'node:zlib';

// Only section 11 (initial memory data) can be stored outside the Worker.
// Keep code, imports, exports, tables and globals in precompiled Wasm.
// Reject start functions and bulk memory modules that need a data count.
function separateData(bytes) {
  if (bytes.subarray(0, 8).toString('hex') !== '0061736d01000000') throw new Error('Expected WebAssembly v1');
  const sections = [bytes.subarray(0, 8)];
  let data = false;
  let pos = 8;
  function length() {
    let n = 0;
    for (let bits = 0; bits < 35 && pos < bytes.length; bits += 7) {
      const b = bytes[pos++];
      n += (b & 127) * 2 ** bits;
      if (b < 128) return n;
    }
    throw new Error('Invalid Wasm section length');
  }
  while (pos < bytes.length) {
    const start = pos;
    const id = bytes[pos++];
    const size = length();
    pos += size;
    if (pos > bytes.length || id === 8 || id === 12) throw new Error('Review Go Wasm initialization');
    if (id === 11) data = true;
    else sections.push(bytes.subarray(start, pos));
  }
  if (!data) throw new Error('No initial data in Go Wasm');
  return Buffer.concat(sections);
}

// Use the build host's WebAssembly loader to apply the segments at their
// original offsets. Never call Go or supply runtime bindings at build time.
function initialMemory(bytes) {
  const module = new WebAssembly.Module(bytes);
  const imports = Object.create(null);
  for (const entry of WebAssembly.Module.imports(module)) {
    if (entry.kind !== 'function') throw new Error('Unsupported Go Wasm import');
    const group = imports[entry.module] ??= Object.create(null);
    group[entry.name] = () => { throw new Error('Unexpected call during Wasm initialization'); };
  }
  const { mem } = new WebAssembly.Instance(module, imports).exports;
  if (!(mem instanceof WebAssembly.Memory)) throw new Error('Missing Go Wasm linear memory');
  return Buffer.from(mem.buffer);
}

// Binaryen is an optional build tool. Nothing is downloaded by this step.
export function compact(dir, optimizer) {
  const path = join(dir, 'app.wasm');
  const input = readFileSync(path);
  const code = separateData(input);
  const plain = initialMemory(input);
  const compressed = gzipSync(plain, { level: 6 });
  const digest = createHash('sha256').update(compressed).digest('hex');
  const source = join(dir, 'code.wasm');
  writeFileSync(source, code);
  console.log('Optimizing the Go application with Binaryen. This can take several minutes.');
  execFileSync(optimizer, [
    source, '--mvp-features', '--enable-sign-ext', '--enable-bulk-memory',
    '--enable-nontrapping-float-to-int', '--enable-mutable-globals', '-Oz', '-o', path,
  ], { stdio: 'inherit', env: { BINARYEN_CORES: '8', ...process.env } });
  const blank = initialMemory(readFileSync(path));
  if (blank.length !== plain.length || blank.some(byte => byte !== 0)) {
    throw new Error('Binaryen changed the Go memory layout');
  }
  mkdirSync('build/data', { recursive: true });
  writeFileSync('build/data/' + digest + '.gz', compressed);
  console.log('Private R2 initialization data:', compressed.length, 'bytes');
  return { digest, size: compressed.length, memory: plain.length };
}
