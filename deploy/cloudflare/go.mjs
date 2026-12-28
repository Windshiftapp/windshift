import './build/worker/wasm_exec.js';

// workers-go gives Go a Proxy around globalThis for request bindings.
// workerd requires its own global as the receiver of fetch().
globalThis.fetch = globalThis.fetch.bind(globalThis);

// The workers-go runtime uses this for synchronous exceptions from JS calls.
globalThis.tryCatch = (fn) => {
  try { return { result: fn() }; }
  catch (error) { return { error }; }
};

// The Go reader copies the current chunk before asking for another. A
// byte stream can reuse the returned buffer even when read() transferred
// the previous view. Synthetic streams may support only default readers.
function streamReader(stream) {
  let reader;
  try {
    reader = stream.getReader({ mode: 'byob' });
  } catch {
    return stream.getReader();
  }
  let view = new Uint8Array(64 * 1024);
  return {
    async read() {
      const result = await reader.read(view);
      if (!result.done) view = new Uint8Array(result.value.buffer);
      return result;
    },
    cancel() { return reader.cancel(); },
  };
}

// Keep one instance per Durable Object. The workers-go default wrapper
// exits after one response. Reset the object if its Go runtime exits.
export function startGo(module, runtime, env, onExit, initialize) {
  const go = new Go();
  go.env = env;
  runtime.streamReader = streamReader;
  return new Promise((resolve, reject) => {
    let ready = false;
    function exited(error) {
      if (ready) onExit();
      else reject(error);
    }
    const instance = new WebAssembly.Instance(module, {
      ...go.importObject,
      workers: { ready() { ready = true; resolve(runtime.binding); } },
    });
    async function run() {
      if (initialize) await initialize(instance.exports.mem);
      await go.run(instance, runtime);
    }
    run().then(() => exited(new Error('Windshift exited')), exited);
  });
}
