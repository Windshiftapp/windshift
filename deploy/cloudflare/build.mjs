import { execFileSync } from 'node:child_process';
import { parseArgs } from 'node:util';
import { createHash } from 'node:crypto';
import { compact } from './compact.mjs';
import { prepareWorkersGo } from './workers-go.mjs';
import { printSizes } from './sizes.mjs';
import { appendFileSync, copyFileSync, existsSync, mkdirSync, mkdtempDisposableSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';

function go(args, overrides = {}) {
  execFileSync('go', args, { stdio: 'inherit', env: { ...process.env, ...overrides } });
}

const { values } = parseArgs({ options: { compact: { type: 'boolean' } } });
const optimizer = process.env.WASM_OPT || 'wasm-opt';
if (values.compact) {
  const result = execFileSync(optimizer, ['--version'], { encoding: 'utf8' }).trim();
  if (!/^wasm-opt version 134\b/.test(result)) throw new Error('Expected Binaryen 134, tested with version_134.a');
  console.log(result);
}
mkdirSync('build', { recursive: true });
using stage = mkdtempDisposableSync('build/stage-');
const dir = stage.path;
go(['run', 'github.com/syumai/workers-go/cmd/workers-assets-gen', '-mode=go', '-o', dir]);

// Keep Cloudflare files separate from the frontend embedded by native Go.
// Name the directory by its contents so old Vite chunks cannot leak into
// the next build and rebuilding does not disturb a running installation.
const frontend = '../../frontend/dist';
if (!existsSync(join(frontend, 'index.html'))) throw new Error('Run npm --prefix ../../frontend run build first');
mkdirSync('worker/frontend/dist', { recursive: true });
copyFileSync(join(frontend, 'index.html'), 'worker/frontend/dist/index.html');
const assets = new Map();
for (const entry of readdirSync(frontend, { recursive: true, withFileTypes: true })) {
  if (!entry.isFile()) continue;
  const path = join(entry.parentPath, entry.name);
  assets.set(relative(frontend, path).replaceAll('\\', '/'), readFileSync(path));
}
assets.set('_headers', readFileSync('_headers'));
assets.set('rest/api/v1/openapi.json', readFileSync('../../api/openapi.json'));
assets.set('rest/api/v2/openapi.json', readFileSync('../../api/openapi-v2.json'));
const hash = bytes => createHash('sha256').update(bytes).digest('hex');
const digest = hash(assets.get('rest/api/v2/openapi.json'));
const version = hash(JSON.stringify([...assets.keys()].sort().map(path => [path, hash(assets.get(path))])));
for (const [path, bytes] of assets) {
  const dest = join('build/assets', version, path);
  if (existsSync(dest) && readFileSync(dest).equals(bytes)) continue;
  mkdirSync(dirname(dest), { recursive: true });
  writeFileSync(dest, bytes);
}

// workerd requires precompiled modules, including SQLite's tiny C callback
// adapters. Generate their WebAssembly imports here instead of compiling at run time.
const dist = 'node_modules/@sqlite.org/sqlite-wasm/dist/';
const source = readFileSync(dist + readdirSync(dist).find(file => file.startsWith('sqlite3-bundler-friendly-')), 'utf8');
const compile = 'new WebAssembly.Module(new Uint8Array(wasmCode))';
if (!source.includes(compile)) throw new Error('Check SQLite callback ABI after upgrading sqlite-wasm');
const imports = [];
const callbacks = [];
for (const [count, result] of [[2, 0], [4, 1], [6, 1]]) {
  const name = 'callback' + count;
  const type = [1, 96, count, ...Array(count).fill(127), result, ...(result ? [127] : [])];
  const wasm = Buffer.from([
    0, 97, 115, 109, 1, 0, 0, 0, 1, type.length, ...type,
    2, 7, 1, 1, 101, 1, 102, 0, 0, 7, 5, 1, 1, 102, 0, 0,
  ]);
  writeFileSync(join(dir, name + '.wasm'), wasm);
  imports.push('import ' + name + ' from "./' + name + '.wasm";');
  callbacks.push(JSON.stringify(wasm.join(',')) + ':' + name);
}
writeFileSync(join(dir, 'sqlite.mjs'), [
  ...imports, 'const callbacks = {' + callbacks.join(',') + '};',
  source.replace(compile, 'callbacks[wasmCode]'),
].join('\n'));
copyFileSync(dist + 'sqlite3.wasm', join(dir, 'sqlite.wasm'));

const flags = ['build', prepareWorkersGo(), '-trimpath'];
const target = { GOOS: 'js', GOARCH: 'wasm' };
// json.Valid requires a contiguous buffer, and a Decoder can buffer an
// entire token. Reuse the pinned Go scanner with a bounded reader for R2.
// Overlay only the attachment helper. Never modify the Go installation.
const goRoot = execFileSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).trim();
const scanner = readFileSync(join(goRoot, 'src/encoding/json/scanner.go'), 'utf8');
const constraint = '//go:build !goexperiment.jsonv2';
if (!scanner.includes(constraint) || !scanner.includes('package json') || !scanner.includes('func (s *scanner) reset()')) {
  throw new Error('Check attachment JSON scanner after upgrading Go');
}
const helper = resolve('../../internal/services/attachmentjson');
mkdirSync('build/attachmentjson', { recursive: true });
copyFileSync(join(goRoot, 'LICENSE'), 'build/attachmentjson/LICENSE');
writeFileSync('build/attachmentjson/scanner.go.tmpl', scanner.replace(constraint, '').replace('package json', 'package attachmentjson'));
writeFileSync('build/attachmentjson.json', JSON.stringify({ Replace: {
  [join(helper, 'reader.go')]: resolve('document.go.tmpl'),
  [join(helper, 'scanner.go')]: resolve('build/attachmentjson/scanner.go.tmpl'),
} }));
const options = values.compact ? ['-gcflags=all=-l'] : [];
go([...flags, ...options, '-overlay=build/attachmentjson.json', '-tags=windshift_model_binding,windshift_static_specs', '-ldflags=-s -w -X windshift/api.v2Digest=' + digest,
  '-o', join(dir, 'app.wasm'), './worker'], target);
go([...flags, '-ldflags=-s -w', '-o', join(dir, 'models.wasm'), './models'], target);
const initialData = values.compact ? compact(dir, optimizer) : null;
// Bind the data digest to the code, independent of the bucket contents.
// Only publish the finished set of modules after both builds succeed.
appendFileSync(join(dir, 'runtime.mjs'), '\nexport const initialData = ' + JSON.stringify(initialData) + ';\n');
mkdirSync('build/worker', { recursive: true });
for (const file of readdirSync(dir)) {
  if (file !== 'code.wasm') copyFileSync(join(dir, file), join('build/worker', file));
}
writeFileSync('build/worker/release.json', JSON.stringify({ version, initialData }));

printSizes();
