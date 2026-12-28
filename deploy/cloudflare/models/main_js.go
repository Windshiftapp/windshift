//go:build !windshift_model_binding

// Command models runs the existing Windshift generation client on a private
// service binding. The Worker has no access to installation storage.
package main

import (
	"context"
	"syscall/js"

	"windshift/deploy/cloudflare/internal/outbound"
	"windshift/internal/llm"
	"windshift/internal/utils"

	"github.com/syumai/workers-go"
)

func main() {
	outbound.Configure()
	utils.SetAllowLocalConnections(false)
	binding := js.Global().Get("context").Get("binding")
	binding.Set("generate", js.FuncOf(func(_ js.Value, args []js.Value) any {
		go generate(args[0], args[1], args[2])
		return nil
	}))
	workers.Ready()
	select {}
}

func generate(input, signal, done js.Value) {
	if signal.Get("aborted").Bool() {
		done.Invoke()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	abort := js.FuncOf(func(js.Value, []js.Value) any { cancel(); return nil })
	defer abort.Release()
	signal.Call("addEventListener", "abort", abort)
	defer signal.Call("removeEventListener", "abort", abort)

	data := make([]byte, input.Length())
	js.CopyBytesToGo(data, input)
	reply, err := llm.RunBoundModel(ctx, data)
	if err != nil {
		done.Invoke()
		return
	}
	out := js.Global().Get("Uint8Array").New(len(reply))
	js.CopyBytesToJS(out, reply)
	done.Invoke(out)
}
