import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempDisposableSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { getWorkerBundleDir, writeRootConfig, writeWorkerConfig } from '@cloudflare/build-output-utils';
import { WorkerConfigSchema } from '@cloudflare/config';
import { targets } from './modules.mjs';

// Profile the same module sets that Miniflare runs. Keep these local build
// outputs separate from any deployable project. No data, secrets or state.
using scratch = mkdtempDisposableSync('build/profile-');
const root = resolve(scratch.path);
await writeRootConfig({ root, buildContext: { isPreview: false } });
for (const [worker, sources, wasm, label] of targets) {
  const directoryName = label === 'app' ? undefined : worker.name;
  const dir = getWorkerBundleDir(root, directoryName);
  const manifest = { type: 'complete', mainModule: worker.entrypoint, modules: {} };
  for (const file of [worker.entrypoint, ...sources, ...wasm]) {
    const dest = join(dir, file);
    mkdirSync(dirname(dest), { recursive: true });
    copyFileSync(file, dest);
    manifest.modules[file] = { type: wasm.includes(file) ? 'wasm' : 'esm' };
  }
  await writeWorkerConfig({ root, config: WorkerConfigSchema.parse(worker), directoryName, manifest });
}
for (const [worker, , , label] of targets) {
  console.log(worker.name);
  const args = [resolve('node_modules/cf/bin/cf'), 'workers', 'check', '--prebuilt',
    '--outfile', resolve('build', label + '.cpuprofile')];
  if (label !== 'app') args.push('--worker', worker.name);
  execFileSync(process.execPath, args, { cwd: root, stdio: 'inherit', windowsHide: true });
}
