import { DurableObject } from 'cloudflare:workers';
import { startGo } from './go.mjs';
import module from './build/worker/models.wasm';

// This private Worker exports only a Durable Object. It receives the allowed
// HTTPS hosts and per-call input, never installation storage or session keys.
export class ModelRuntime extends DurableObject {
  #running;
  #active = new Map();

  #start() {
    return startGo(module, { binding: {}, env: this.env }, {}, () => {
      this.ctx.abort('Model runtime exited');
    }).catch(error => {
      this.#running = undefined;
      throw error;
    });
  }

  async generate(id, payload) {
    const controller = new AbortController();
    this.#active.set(id, controller);
    try {
      const binding = await (this.#running ??= this.#start());
      return await new Promise(done => binding.generate(payload, controller.signal, done));
    } finally {
      this.#active.delete(id);
    }
  }

  cancel(id) {
    this.#active.get(id)?.abort();
  }
}
