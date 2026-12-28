import { readFileSync, statSync } from 'node:fs';
import { parseArgs } from 'node:util';
import { gzipSync } from 'node:zlib';
import { targets } from './modules.mjs';

const MiB = 2 ** 20;
const limit = 64 * MiB;

// Read the primary module's single wasm32 memory in 64 KiB pages.
// Go defines it. The pinned SQLite module imports it before its functions.
function initialMemory(bytes) {
  let pos = 8;
  function uint() {
    let value = 0;
    for (let shift = 0; shift < 35 && pos < bytes.length; shift += 7) {
      const byte = bytes[pos++];
      value += (byte & 127) * (2 ** shift);
      if (byte < 128) return value;
    }
    throw new Error('Invalid Wasm integer');
  }
  function name() {
    const size = uint();
    const value = bytes.toString('utf8', pos, pos + size);
    pos += size;
    return value;
  }
  while (pos < bytes.length) {
    const id = bytes[pos++];
    const length = uint();
    const end = pos + length;
    if (id === 2 && uint() > 0 && name() === 'env' && name() === 'memory' && uint() === 2) {
      if (uint() > 1) break;
      return uint() * 65536;
    } else if (id === 5) {
      if (uint() !== 1 || uint() > 1) break;
      return uint() * 65536;
    }
    pos = end;
  }
  throw new Error('Check Wasm memory layout');
}

// Count modules from the same manifests as the simulator. Static Assets
// are served separately. Gzip is shown only for comparison.
export function printSizes(details = false) {
  let fits = true;
  for (const [worker, sources, wasm, label] of targets) {
    const files = [worker.entrypoint, ...sources, ...wasm];
    const bytes = files.reduce((sum, name) => sum + statSync(name).size, 0);
    console.log(worker.name, bytes, 'bytes,', (bytes / MiB).toFixed(2), 'MiB');
    if (bytes > limit) {
      fits = false;
      console.warn('Local simulation only.', worker.name, 'exceeds the hosted 64 MiB limit.');
    }
    if (details) {
      const parts = files.map(file => readFileSync(file));
      const memory = initialMemory(parts[files.indexOf(wasm[0])]);
      console.log('  Initial', label === 'database' ? 'SQLite' : 'Go', 'memory', memory / MiB, 'MiB');
      console.log('  Estimated gzip', (gzipSync(Buffer.concat(parts), { level: 6 }).length / MiB).toFixed(2), 'MiB');
    }
  }
  return fits;
}

if (import.meta.main) {
  const { values } = parseArgs({ options: { check: { type: 'boolean' } } });
  if (!printSizes(true) && values.check) process.exitCode = 1;
}
