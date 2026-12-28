import { bindings, defineConfig, exports, triggers } from 'cf/config';

const name = 'windshift-local';
const webhookQueue = 'windshift-local-webhooks';
const compatibilityDate = '2026-12-08';
const compatibilityFlags = ['request_signal_passthrough'];
const db = bindings.d1({ id: '00000000-0000-4000-8000-000000000001', dev: { remote: false } });

export const database = {
  name: name + '-database',
  entrypoint: 'database.mjs',
  compatibilityDate,
  compatibilityFlags,
  workersDev: false,
  previewUrls: false,
  exports: {
    DatabaseRuntime: exports.durableObject({ storage: 'sqlite' }),
  },
  env: { DB: db },
};

export const models = {
  name: name + '-models',
  entrypoint: 'models.mjs',
  compatibilityDate,
  compatibilityFlags,
  workersDev: false,
  previewUrls: false,
  exports: {
    ModelRuntime: exports.durableObject({ storage: 'sqlite' }),
  },
};

export default defineConfig({
  worker: {
    name,
    compatibilityDate,
    compatibilityFlags,
    entrypoint: 'index.mjs',
    workersDev: false,
    previewUrls: false,
    triggers: [
      triggers.scheduled({ schedule: '* * * * *' }),
      triggers.queue({ name: webhookQueue, maxBatchSize: 8, maxBatchTimeout: 1, maxRetries: 3, retryDelay: 2 }),
    ],
    exports: {
      Installation: exports.durableObject({ storage: 'sqlite' }),
    },
    assets: { htmlHandling: 'none', runWorkerFirst: ['/', '/index.html', '/board/*', '/api/*', '/rest/*', '/healthz', '/readyz'] },
    env: {
      ASSETS: bindings.assets(),
      SESSION_SECRET: bindings.secret(),
      INSTALLATIONS: bindings.durableObject({ worker: name, exportName: 'Installation' }),
      MODELS: bindings.durableObject({ worker: models.name, exportName: 'ModelRuntime' }),
      DATABASE: bindings.durableObject({ worker: database.name, exportName: 'DatabaseRuntime' }),
      ATTACHMENTS: bindings.r2({ name: 'windshift-local-attachments', dev: { remote: false } }),
      IMPORTS: bindings.r2({ name: 'windshift-local-imports', dev: { remote: false } }),
      RUNTIME_DATA: bindings.r2({ name: 'windshift-local-runtime', dev: { remote: false } }),
      PLUGINS: bindings.r2({ name: 'windshift-local-plugins', dev: { remote: false } }),
      EMAIL: bindings.sendEmail({ dev: { remote: false } }),
      WEBHOOKS: bindings.queue<string>({ name: webhookQueue, dev: { remote: false } }),
      DB: db,
    },
    observability: { enabled: true, traces: { enabled: true } },
  },
});
