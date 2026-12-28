import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';

// Change only private build copies pinned by go.sum. Never edit GOMODCACHE
// or the native build's module file.
function copyModule(module, version, dir, patch) {
  const info = JSON.parse(execFileSync('go', ['mod', 'download', '-json', module], { encoding: 'utf8' }));
  if (info.Path !== module || info.Version !== version || info.Replace || !info.Dir) {
    throw new Error('Review Worker adapters before upgrading ' + module);
  }
  for (const entry of readdirSync(info.Dir, { recursive: true, withFileTypes: true })) {
    if (!entry.isFile() || entry.name.endsWith('_test.go')) continue;
    if (!entry.name.endsWith('.go') && !['go.mod', 'LICENSE.md', 'LICENSE', 'version.txt'].includes(entry.name)) continue;
    const file = join(entry.parentPath, entry.name);
    const dest = join(dir, relative(info.Dir, file));
    mkdirSync(dirname(dest), { recursive: true });
    const text = readFileSync(file, 'utf8');
    writeFileSync(dest, patch ? patch(dest, text) : text);
  }
  return 'replace ' + module + ' => ./deploy/cloudflare/' + dir + '\n';
}

// The pinned Fantasy client also links AWS and Google credential chains.
// Windshift only selects the direct Anthropic HTTP provider. Keep all its
// generation logic, and fail closed if a future adapter requests cloud auth.
function prepareProviders() {
  const dir = 'build/fantasy';
  const provider = join(dir, 'providers/anthropic');
  return copyModule('charm.land/fantasy', 'v0.48.4', dir, (dest, text) => {
    if (dest === join(provider, 'bedrock.go') || dest === join(provider, 'google.go')) {
      return '//go:build ignore\n\n' + text;
    }
    if (dest !== join(provider, 'anthropic.go')) return text;
    const start = text.indexOf('\tif a.options.vertexProject');
    const end = text.indexOf('\treturn languageModel{', start);
    if (start < 0 || end < 0) throw new Error('Check Fantasy HTTP client selection');
    const guard = 'if a.options.useBedrock || a.options.vertexProject != "" || a.options.vertexLocation != "" {'
      + 'return nil, fmt.Errorf("Windshift Workers require direct HTTPS") }\n';
    let source = text.slice(0, start) + guard + text.slice(end);
    for (const name of [
      'github.com/anthropics/anthropic-sdk-go/bedrock', 'github.com/anthropics/anthropic-sdk-go/vertex',
      'github.com/aws/aws-sdk-go-v2/config', 'golang.org/x/oauth2/google',
    ]) {
      source = source.replace('\t"' + name + '"\n', '');
    }
    return source;
  });
}

// Go/Wasm has no preemptive scheduler. A CPU-only action can otherwise
// finish long after its context deadline without giving vm.Interrupt a
// chance to run. Yield at the existing interrupt check in both dispatch
// loops. Count per VM across nested calls and preserve native Sobek.
function prepareScripts() {
  const dir = 'build/sobek';
  return copyModule('github.com/grafana/sobek', 'v0.0.0-20260406180825-6d789dcdd177', dir, (dest, text) => {
    if (dest !== join(dir, 'vm.go')) return text;
    const vm = 'type vm struct {';
    const check = 'if interrupted = atomic.LoadUint32(&vm.interrupted) != 0; interrupted {';
    if (!text.includes(vm) || text.split(check).length !== 3) throw new Error('Check Sobek interrupt loops');
    return text.replace(vm, vm + '\n\tworkerSteps uint32').replaceAll(check,
      'vm.workerSteps++\n\t\tif vm.workerSteps == 32768 {\n' +
      '\t\t\tvm.workerSteps = 0\n\t\t\ttime.Sleep(time.Millisecond)\n\t\t}\n\t\t' + check);
  });
}

// workers-go normally exits when the response body closes. Windshift keeps the
// instance alive for multiple requests, so it also needs callback cleanup.
export function prepareWorkersGo() {
  const dir = 'build/workers-go';
  const replacements = copyModule('github.com/syumai/workers-go', 'v0.36.0', dir, (dest, text) => {
    if (dest === join(dir, 'handler_js.go')) {
      // A disconnect can occur while waiting for a slot, before headers
      // exist. After headers, body cancellation must also unsubscribe SSE.
      if (!text.includes('defer writer.Close()') || !text.includes('&appCloser{reader}')) {
        throw new Error('Check workers-go request lifecycle');
      }
      text = text
        .replace('io.ReadCloser\n}', 'io.ReadCloser\n\tcancel context.CancelFunc\n}')
        .replace('return c.ReadCloser.Close()', 'c.cancel()\n\treturn c.ReadCloser.Close()')
        .replace('req = req.WithContext(ctx)', 'ctx, cancel := context.WithCancel(ctx)\n\treq = req.WithContext(ctx)')
        .replace('&appCloser{reader}', '&appCloser{reader, cancel}')
        .replace('defer writer.Close()', `defer writer.Close()
		defer cancel()
		if signal := reqObj.Get("signal"); signal.Truthy() {
			if signal.Get("aborted").Bool() {
				return
			}
			stop := js.FuncOf(func(js.Value, []js.Value) any {
				cancel()
				_ = reader.Close()
				return nil
			})
			defer stop.Release()
			signal.Call("addEventListener", "abort", stop)
			defer signal.Call("removeEventListener", "abort", stop)
		}`);
    }
    if (dest === join(dir, 'cloudflare/d1/rows.go')) {
      const length = 'rowArrayLen := rowArray.Length()';
      if (!text.includes(length)) throw new Error('Check workers-go D1 row decoding');
      text = text.replace(length, `if rowArray.Type() == js.TypeString {
		if err := decodeRow(rowArray.String(), dest); err != nil {
			return err
		}
		r.currentRow++
		return nil
	}
	` + length);
    }
    if (dest === join(dir, 'internal/jsutil/stream.go')) {
      const end = text.indexOf('// readerToReadableStream implements');
      const reader = 'sr.stream.Call("getReader")';
      const allocation = 'chunk := make([]byte, result.Get("byteLength").Int())';
      if (end < 0 || !text.includes(reader) || !text.includes(allocation)) {
        throw new Error('Unrecognized workers-go stream API');
      }
      // Reuse the reader's own bytes.Buffer for CopyBytesToGo.
      text = text.slice(0, end)
        .replace(reader, 'js.Global().Get("context").Call("streamReader", sr.stream)')
        .replace(allocation, 'size := result.Get("byteLength").Int()\n' +
          '\t\t\tsr.buf.Reset()\n\t\t\tsr.buf.Grow(size)\n\t\t\tchunk := sr.buf.AvailableBuffer()[:size]') +
        readFileSync('stream.go.tmpl', 'utf8');
    }
    if (['stream.go', 'jsutil.go'].some(f => dest === join(dir, 'internal/jsutil', f))) {
      // Only one branch of a JS promise runs. Release both js.Func handles.
      const patched = text.replace(/defer (then|catch)\.Release\(\)/g, 'defer then.Release(); defer catch.Release()');
      if (patched === text) throw new Error('Unrecognized workers-go promise API');
      text = patched;
    }
    return text;
  });

  copyFileSync('r2.go.tmpl', join(dir, 'cloudflare/r2/stream_js.go'));
  copyFileSync('columns.go.tmpl', join(dir, 'cloudflare/d1/columns_js.go'));
  const mod = 'build/worker.mod';
  copyFileSync('../../go.sum', 'build/worker.sum');
  const root = readFileSync('../../go.mod', 'utf8');
  writeFileSync(mod, root + '\n' + replacements + prepareProviders() + prepareScripts());
  return '-modfile=' + mod;
}
