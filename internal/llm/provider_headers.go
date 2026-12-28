package llm

import (
	"net/url"
	"strings"

	"github.com/google/uuid"
)

const (
	anthropicCatalogAPIVersion = "2026-10-21"
	anthropicLegacyAPIVersion  = "2023-06-01"
)

func isOfficialAnthropicEndpoint(endpoint *url.URL) bool {
	return endpoint != nil && endpoint.Scheme == "https" && strings.EqualFold(endpoint.Hostname(), "api.anthropic.com")
}

// NewSessionID returns a fresh, unique conversation/session identifier with an
// optional human-readable prefix. Callers use it to give a logical conversation
// one stable id; the header transport uses it as the per-request fallback.
func NewSessionID(prefix string) string {
	id := uuid.New().String()
	if prefix == "" {
		return id
	}
	return prefix + "-" + id
}
