import config, { database, models } from './cloudflare.config.ts';

// Shared allowlists for the workerd manifests and uncompressed size checks.
// The workers-go single-request wrapper and all build inputs stay out.
export const modelScripts = ['go.mjs', 'build/worker/wasm_exec.js'];
export const modelBinaries = ['build/worker/models.wasm'];
export const scripts = [
  ...modelScripts,
  'database-client.mjs',
  'webhooks.mjs',
  'build/worker/runtime.mjs',
];
export const binaries = ['build/worker/app.wasm'];
export const databaseScripts = [
  'transactions.mjs',
  'snapshot.mjs',
  'item-rows.mjs',
  'build/worker/sqlite.mjs',
];
export const databaseBinaries = ['sqlite', 'callback2', 'callback4', 'callback6']
  .map(name => 'build/worker/' + name + '.wasm');

export const targets = [
  [config.worker, scripts, binaries, 'app'],
  [models, modelScripts, modelBinaries, 'models'],
  [database, databaseScripts, databaseBinaries, 'database'],
];
