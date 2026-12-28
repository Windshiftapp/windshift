package llm

import (
	"context"
	"time"
)

// These types belong to the private service binding. The wire format keeps
// server-only settings separate from the public CompletionRequest and Usage.
type modelCall struct {
	BaseURL        string
	Model          string
	APIKey         string
	Protocol       string
	ChatPath       string
	ProviderConfig string
	Timeout        time.Duration
	UserAgent      string
	SessionHeader  string

	Request           CompletionRequest
	SessionID         string
	EnablePromptCache bool
	CodingAgent       bool
	LegacyTokens      bool
}

type modelResult struct {
	Response     *CompletionResponse
	Cost         *float64
	LegacyTokens bool
	Message      string
	Cause        string
}

// Preserve errors.Is checks across the private service boundary.
var modelErrors = []error{
	ErrConnectionFailed, ErrServiceNotReady, ErrAPIError, ErrNotConfigured,
	ErrInvalidStructuredOutput, ErrNoResponse, context.Canceled, context.DeadlineExceeded,
}
