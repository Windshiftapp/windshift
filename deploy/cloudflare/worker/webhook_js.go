package main

import (
	"syscall/js"

	"windshift/internal/server"

	"github.com/syumai/workers-go/cloudflare"
)

// Await D1 acceptance. Cloudflare delivers the notification independently
// of this request.
func storeWebhook(data []byte) bool {
	result := make(chan bool, 1)
	done := js.FuncOf(func(_ js.Value, args []js.Value) any {
		result <- args[0].Bool()
		return nil
	})
	defer done.Release()
	cloudflare.GetBinding("STORE_WEBHOOK").Invoke(string(data), done)
	return <-result
}

func attachWebhooks(app *server.Server) {
	binding := js.Global().Get("context").Get("binding")
	binding.Set("deliverWebhook", js.FuncOf(func(_ js.Value, args []js.Value) any {
		id, data, done := args[0].String(), []byte(args[1].String()), args[2]
		go func() { done.Invoke(app.DeliverQueuedWebhook(id, data)) }()
		return nil
	}))
}
