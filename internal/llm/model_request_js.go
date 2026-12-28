//go:build windshift_model_binding

package llm

import (
	"context"
	"encoding/json"
	"errors"
	"syscall/js"

	"github.com/syumai/workers-go/cloudflare"
)

// The main Worker owns the connection, operator controls and negotiation
// state. Only the generation step needs to load the provider SDKs.
type fantasyClient struct {
	opts             fantasyClientOptions
	completionTokens completionTokenNegotiator
}

func newFantasyClient(opts fantasyClientOptions) *fantasyClient {
	return &fantasyClient{opts: opts}
}

func (c *fantasyClient) Available() bool {
	return cloudflare.GetBinding("MODEL_CALL").Type() == js.TypeFunction
}

func (c *fantasyClient) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !c.Available() {
		return nil, ErrNotConfigured
	}
	o := c.opts
	call := modelCall{
		BaseURL: o.baseURL, Model: o.model, APIKey: o.apiKey, Protocol: o.protocol, ChatPath: o.chatPath,
		ProviderConfig: o.providerConfig, Timeout: o.timeout, UserAgent: o.userAgent, SessionHeader: o.sessionHeader,
		Request: req, SessionID: SessionIDFromContext(ctx), EnablePromptCache: req.EnablePromptCache, CodingAgent: req.CodingAgent,
		LegacyTokens: c.completionTokens.useLegacy.Load(),
	}
	data, err := json.Marshal(call)
	if err != nil {
		return nil, err
	}
	request := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(request, data)
	result := make(chan []byte, 1)
	var done js.Func
	done = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer done.Release()
		var payload []byte
		if len(args) == 1 && args[0].Type() == js.TypeObject {
			payload = make([]byte, args[0].Length())
			js.CopyBytesToGo(payload, args[0])
		}
		result <- payload
		return nil
	})
	abort := cloudflare.GetBinding("MODEL_CALL").Invoke(request, done)
	var reply modelResult
	select {
	case <-ctx.Done():
		abort.Invoke()
		return nil, ctx.Err()
	case payload := <-result:
		if len(payload) == 0 || json.Unmarshal(payload, &reply) != nil {
			return nil, ErrConnectionFailed
		}
	}
	if reply.LegacyTokens {
		c.completionTokens.useLegacy.Store(true)
	}
	if reply.Message != "" {
		for _, cause := range modelErrors {
			if reply.Cause == cause.Error() {
				return nil, &boundModelError{reply.Message, cause}
			}
		}
		return nil, errors.New(reply.Message)
	}
	if reply.Response == nil {
		return nil, ErrNoResponse
	}
	reply.Response.Usage.ProviderCostUSD = reply.Cost
	return reply.Response, nil
}

type boundModelError struct {
	message string
	cause   error
}

func (e *boundModelError) Error() string { return e.message }
func (e *boundModelError) Unwrap() error { return e.cause }
