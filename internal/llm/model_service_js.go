//go:build !windshift_model_binding

package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// RunBoundModel serves a single private request. Calls never share provider
// state, keys or mutable replay data in the service Worker.
func RunBoundModel(ctx context.Context, input []byte) ([]byte, error) {
	var call modelCall
	if err := json.Unmarshal(input, &call); err != nil {
		return nil, err
	}
	c := newFantasyClient(fantasyClientOptions{
		baseURL: call.BaseURL, model: call.Model, apiKey: call.APIKey, protocol: call.Protocol,
		chatPath: call.ChatPath, providerConfig: call.ProviderConfig, timeout: call.Timeout,
		userAgent: call.UserAgent, sessionHeader: call.SessionHeader,
	})
	c.completionTokens.useLegacy.Store(call.LegacyTokens)
	call.Request.EnablePromptCache = call.EnablePromptCache
	call.Request.CodingAgent = call.CodingAgent
	response, err := c.Complete(WithSessionID(ctx, call.SessionID), call.Request)
	result := modelResult{LegacyTokens: c.completionTokens.useLegacy.Load()}
	if err != nil {
		result.Message = err.Error()
		if call.APIKey != "" {
			result.Message = strings.ReplaceAll(result.Message, call.APIKey, "[redacted]")
		}
		for _, cause := range modelErrors {
			if errors.Is(err, cause) {
				result.Cause = cause.Error()
				break
			}
		}
	} else if response != nil {
		result.Response = response
		result.Cost = response.Usage.ProviderCostUSD
	}
	return json.Marshal(result)
}
