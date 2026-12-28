package llm

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Keep the per-model cache and the connection probe identical for local
// clients and the Worker binding. Only Complete crosses the service boundary.
type dynamicFantasyClient struct {
	endpoint string
	apiKey   string
	timeout  time.Duration
	mu       sync.Mutex
	models   map[string]*fantasyClient
}

func newDynamicFantasyClient(endpoint, apiKey string, timeout time.Duration) *dynamicFantasyClient {
	return &dynamicFantasyClient{endpoint: endpoint, apiKey: apiKey, timeout: timeout, models: make(map[string]*fantasyClient)}
}

func (c *dynamicFantasyClient) modelClient(model string) *fantasyClient {
	c.mu.Lock()
	defer c.mu.Unlock()
	if client := c.models[model]; client != nil {
		return client
	}
	client := newFantasyClient(fantasyClientOptions{
		baseURL:  c.endpoint,
		model:    model,
		apiKey:   c.apiKey,
		protocol: APIContractChatCompletions,
		chatPath: "/v1/chat/completions",
		timeout:  c.timeout,
	})
	c.models[model] = client
	return client
}

func (c *dynamicFantasyClient) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	return c.modelClient(req.Model).Complete(ctx, req)
}

func (c *dynamicFantasyClient) Health(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"/health", http.NoBody)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConnectionFailed, err)
	}
	if c.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	response, err := newAdminConfiguredHTTPClient(c.timeout).Do(request) //nolint:gosec // admin-configured endpoint
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConnectionFailed, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return ErrServiceNotReady
	}
	return nil
}

func (c *dynamicFantasyClient) Available() bool { return true }

// fantasyClientOptions is the resolved configuration for one provider/model
// generation client. It is a struct rather than positional arguments because
// the header fields are only meaningful for some providers.
type fantasyClientOptions struct {
	baseURL        string
	model          string
	apiKey         string
	protocol       string
	chatPath       string
	providerConfig string
	timeout        time.Duration
	userAgent      string
	sessionHeader  string
}

// Health exercises the same request shape in-product chat sends so a provider
// that rejects chat's temperature, tools, or configured reasoning also fails
// the admin connection test.
func (c *fantasyClient) Health(ctx context.Context) error {
	_, err := c.Complete(ctx, ConnectionProbeRequest())
	if err != nil {
		if isCompletionTokenLimitError(err) {
			return nil
		}
		return fmt.Errorf("%w: %w", ErrConnectionFailed, err)
	}
	return nil
}
