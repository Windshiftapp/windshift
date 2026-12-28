//go:build !windshift_model_binding

package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// These settings and checks belong to the SDK adapter. They run in the
// provider Worker or the native application, alongside the provider request.

// providerHeaderTransport adds provider-mandated identifying headers to every
// outbound generation request. It sits above the SDK transport so it applies to
// all three wire protocols (Chat Completions, Responses, Anthropic Messages)
// and to retries of the same request.
type providerHeaderTransport struct {
	next          http.RoundTripper
	userAgent     string
	sessionHeader string
	stripHeaders  []string
}

func (t *providerHeaderTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	for _, header := range t.stripHeaders {
		request.Header.Del(header)
	}
	if t.userAgent != "" {
		request.Header.Set("User-Agent", t.userAgent)
	}
	if t.sessionHeader != "" && request.Header.Get(t.sessionHeader) == "" {
		session := SessionIDFromContext(request.Context())
		if session == "" {
			session = NewSessionID("")
		}
		request.Header.Set(t.sessionHeader, session)
	}
	return t.next.RoundTrip(request)
}

// reservedProviderConfigKeys are provider_config keys that windshift interprets
// itself and must NOT be merged into the outbound provider request body. The
// blob is otherwise pass-through (MergeProviderConfig*), so without this guard a
// key like vision_mode would be sent to OpenAI/OpenRouter as an unknown request
// field and could be rejected.
var reservedProviderConfigKeys = map[string]bool{
	providerConfigVisionModeKey:      true,
	providerConfigAPIContractKey:     true,
	providerConfigReasoningLevelKey:  true,
	providerConfigMaxOutputTokensKey: true,
}

// providerConfigReasoningOverrideBody returns the operator-supplied
// provider-native reasoning fields. Protocols that take generic provider_config
// passthrough (Responses, Chat Completions) forward them through the request
// body already; this accessor lets the Anthropic path forward them verbatim too.
func providerConfigReasoningOverrideBody(raw string) map[string]any {
	var cfg map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return nil
	}
	body := map[string]any{}
	for _, key := range reasoningOverrideKeys {
		rawValue, ok := cfg[key]
		if !ok {
			continue
		}
		var value any
		if json.Unmarshal(rawValue, &value) == nil {
			body[key] = value
		}
	}
	if len(body) == 0 {
		return nil
	}
	return body
}

func rejectsModernCompletionTokenParameter(err error) bool {
	if !errors.Is(err, ErrAPIError) {
		return false
	}
	message := strings.ToLower(err.Error())
	if (!strings.Contains(message, "status 400") && !strings.Contains(message, "status 422")) ||
		!strings.Contains(message, modernCompletionTokenParameter) {
		return false
	}
	for _, marker := range []string{
		"unsupported parameter",
		"not supported",
		"unknown parameter",
		"unknown field",
		"unrecognized request argument",
		"extra inputs are not permitted",
		"invalid parameter",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func validateStructuredMessage(message *Message, schema []byte) error {
	content := stripMarkdownCodeBlock(message.Content)
	if err := validateStructuredJSON(schema, []byte(content)); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidStructuredOutput, err)
	}
	message.Content = content
	return nil
}
