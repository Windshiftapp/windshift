// Package e2b talks to an E2B-compatible sandbox API.
//
// Sandbox lifecycle uses the documented REST API (POST /v2/sandboxes,
// POST /sandboxes/{id}/timeout, DELETE /sandboxes/{id}, POST /v2/sandboxes/{id}/connect).
// Process stdin and stdout use the envd Connect protocol on the sandbox host:
// process.Process/Start, process.Process/StreamInput, and process.Process/Connect.
package e2b

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const envdPort = "49983"

// Sandbox is one running sandbox the controller can attach to.
type Sandbox struct {
	ID              string
	EnvdAccessToken string
	Domain          string
	APIBase         string
	// SandboxBase is the origin that serves sandbox (envd) traffic. Self-hosted
	// E2B returns no Domain, so the operator sets this when the sandbox traffic
	// origin differs from the control API origin.
	SandboxBase string
}

// ProcEvent is one decoded envd process event.
type ProcEvent struct {
	PID      int
	Stdout   string
	Stderr   string
	ExitCode *int
	Err      error
}

// Client is an HTTP client for one E2B-compatible endpoint.
type Client struct {
	APIBase string
	APIKey  string
	// SandboxBase is the origin that serves sandbox (envd) traffic, when it is
	// not the control API origin. Empty keeps the provider-returned domain and
	// the APIBase fallback.
	SandboxBase string
	HTTP        *http.Client
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// CreateRequest is the subset of POST /v2/sandboxes this controller sends.
type CreateRequest struct {
	TemplateID string
	Timeout    time.Duration
	AllowOut   []string
	Metadata   map[string]string
	// IdempotencyKey is a per-create id the provider dedupes on, so a retried
	// create cannot open a second sandbox for the same attempt.
	IdempotencyKey string
}

// Create opens one sandbox. CPU and memory are left to the template.
func (c *Client) Create(ctx context.Context, req CreateRequest) (Sandbox, error) {
	timeout := int(req.Timeout.Seconds())
	if timeout < 1 {
		timeout = 1
	}
	body := map[string]any{
		"templateID": req.TemplateID,
		"timeout":    timeout,
		"autoPause":  false,
		"network": map[string]any{
			"denyOut":  []string{"0.0.0.0/0"},
			"allowOut": req.AllowOut,
		},
	}
	if len(req.Metadata) > 0 {
		body["metadata"] = req.Metadata
	}
	var out sandboxResponse
	headers := map[string]string{}
	if req.IdempotencyKey != "" {
		headers["Idempotency-Key"] = req.IdempotencyKey
	}
	if err := c.apiJSONHeaders(ctx, http.MethodPost, "/v2/sandboxes", body, &out, headers); err != nil {
		return Sandbox{}, err
	}
	if out.SandboxID == "" {
		return Sandbox{}, fmt.Errorf("e2b create: response has no sandboxID")
	}
	return Sandbox{ID: out.SandboxID, EnvdAccessToken: out.EnvdAccessToken, Domain: out.Domain, APIBase: c.APIBase, SandboxBase: c.SandboxBase}, nil
}

// Connect refreshes a sandbox and returns a new envd access token.
func (c *Client) Connect(ctx context.Context, sandboxID string, timeout time.Duration) (Sandbox, error) {
	secs := int(timeout.Seconds())
	if secs < 1 {
		secs = 1
	}
	var out sandboxResponse
	path := "/v2/sandboxes/" + url.PathEscape(sandboxID) + "/connect"
	if err := c.apiJSON(ctx, http.MethodPost, path, map[string]any{"timeout": secs}, &out); err != nil {
		return Sandbox{}, err
	}
	if out.SandboxID == "" {
		out.SandboxID = sandboxID
	}
	return Sandbox{ID: out.SandboxID, EnvdAccessToken: out.EnvdAccessToken, Domain: out.Domain, APIBase: c.APIBase, SandboxBase: c.SandboxBase}, nil
}

// SetTimeout sets the sandbox TTL to timeout from now.
func (c *Client) SetTimeout(ctx context.Context, sandboxID string, timeout time.Duration) error {
	secs := int(timeout.Seconds())
	if secs < 1 {
		secs = 1
	}
	path := "/sandboxes/" + url.PathEscape(sandboxID) + "/timeout"
	return c.apiJSON(ctx, http.MethodPost, path, map[string]any{"timeout": secs}, nil)
}

// Kill destroys a sandbox. A missing sandbox is not an error.
func (c *Client) Kill(ctx context.Context, sandboxID string) error {
	path := "/sandboxes/" + url.PathEscape(sandboxID)
	err := c.apiJSON(ctx, http.MethodDelete, path, nil, nil)
	var status *StatusError
	if err != nil && asStatus(err, &status) && status.Code == http.StatusNotFound {
		return nil
	}
	return err
}

// CommandRequest starts one process inside a sandbox.
type CommandRequest struct {
	Cmd  string
	Args []string
	Env  map[string]string
	Cwd  string
	// Stdin keeps the process attached so later StreamStdin calls can write to it.
	Stdin bool
}

// StartCommand starts a process and returns its pid plus a stream of events.
// The stream is closed when the process ends, the context is canceled, or envd
// closes the RPC.
func (c *Client) StartCommand(ctx context.Context, sb Sandbox, req CommandRequest) (int, <-chan ProcEvent, error) {
	process := map[string]any{"cmd": req.Cmd, "stdin": req.Stdin}
	if len(req.Args) > 0 {
		process["args"] = req.Args
	}
	if len(req.Env) > 0 {
		process["envs"] = req.Env
	}
	if req.Cwd != "" {
		process["cwd"] = req.Cwd
	}
	raw, err := c.openProcessStream(ctx, sb, "/process.Process/Start", []any{map[string]any{"process": process}})
	if err != nil {
		return 0, nil, err
	}
	var pid int
	var buffered []ProcEvent
	for ev := range raw {
		if ev.Err != nil && ev.PID == 0 && ev.Stdout == "" && ev.Stderr == "" && ev.ExitCode == nil {
			return 0, nil, ev.Err
		}
		if pid == 0 && ev.PID != 0 {
			pid = ev.PID
		}
		if ev.Stdout != "" || ev.Stderr != "" || ev.ExitCode != nil || ev.Err != nil {
			buffered = append(buffered, ev)
		}
		if pid != 0 {
			break
		}
	}
	if pid == 0 {
		return 0, nil, fmt.Errorf("e2b start: process stream ended before a pid")
	}
	out := make(chan ProcEvent, 16)
	go func() {
		defer close(out)
		for _, ev := range buffered {
			out <- ev
		}
		for ev := range raw {
			out <- ev
		}
	}()
	return pid, out, nil
}

// ConnectCommand resumes the event stream for a process that is already running.
func (c *Client) ConnectCommand(ctx context.Context, sb Sandbox, pid int) (<-chan ProcEvent, error) {
	return c.openProcessStream(ctx, sb, "/process.Process/Connect", []any{
		map[string]any{"process": map[string]any{"pid": pid}},
	})
}

// StreamStdin writes one chunk to a process started with Stdin set.
func (c *Client) StreamStdin(ctx context.Context, sb Sandbox, pid int, data string) error {
	messages := []any{
		map[string]any{"start": map[string]any{"process": map[string]any{"pid": pid}}},
		map[string]any{"data": map[string]any{"input": map[string]any{"stdin": base64.StdEncoding.EncodeToString([]byte(data))}}},
	}
	var body bytes.Buffer
	if err := writeConnectFrames(&body, messages...); err != nil {
		return err
	}
	_, err := c.envd(ctx, sb, "/process.Process/StreamInput", body.Bytes())
	return err
}

type sandboxResponse struct {
	SandboxID       string `json:"sandboxID"`
	EnvdAccessToken string `json:"envdAccessToken"`
	Domain          string `json:"domain"`
}

// StatusError is a non-success response from the E2B API.
type StatusError struct {
	Code int
	Body string
}

// Retryable reports whether err is a transient provider failure worth retrying
// rather than a permanent one. A transport error is retryable; a 4xx other than
// 408/429 is not.
func Retryable(err error) bool {
	var status *StatusError
	if !errors.As(err, &status) {
		return true
	}
	switch status.Code {
	case http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// Ambiguous reports whether a failed create may have succeeded anyway: a
// transport error or a gateway timeout leaves the sandbox's fate unknown, so
// the caller must reconcile before retrying. A definite 4xx/5xx response means
// no sandbox was created.
func Ambiguous(err error) bool {
	var status *StatusError
	if !errors.As(err, &status) {
		return true
	}
	switch status.Code {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// SandboxInfo is one sandbox from the provider list.
type SandboxInfo struct {
	ID       string
	Metadata map[string]string
}

// List returns the provider's sandboxes so a controller can reconcile an
// ambiguous create by its metadata.
func (c *Client) List(ctx context.Context) ([]SandboxInfo, error) {
	var out []struct {
		SandboxID string            `json:"sandboxID"`
		Metadata  map[string]string `json:"metadata"`
	}
	if err := c.apiJSON(ctx, http.MethodGet, "/v2/sandboxes", nil, &out); err != nil {
		return nil, err
	}
	sandboxes := make([]SandboxInfo, 0, len(out))
	for _, sb := range out {
		sandboxes = append(sandboxes, SandboxInfo{ID: sb.SandboxID, Metadata: sb.Metadata})
	}
	return sandboxes, nil
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("e2b api: status %d: %s", e.Code, e.Body)
}

func asStatus(err error, target **StatusError) bool {
	se, ok := err.(*StatusError)
	if !ok {
		return false
	}
	*target = se
	return true
}

func (c *Client) apiJSON(ctx context.Context, method, path string, body any, dest any) error {
	return c.apiJSONHeaders(ctx, method, path, body, dest, nil)
}

func (c *Client) apiJSONHeaders(ctx context.Context, method, path string, body, dest any, headers map[string]string) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	endpoint := strings.TrimRight(c.APIBase, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, payload)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		if value != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(respBody))}
	}
	if dest == nil || len(respBody) == 0 {
		return nil
	}
	if err := json.Unmarshal(respBody, dest); err != nil {
		return fmt.Errorf("e2b api decode: %w", err)
	}
	return nil
}

func (c *Client) envd(ctx context.Context, sb Sandbox, path string, body []byte) ([]byte, error) {
	endpoint := envdBase(sb) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("E2b-Sandbox-Id", sb.ID)
	req.Header.Set("E2b-Sandbox-Port", envdPort)
	req.Header.Set("X-Access-Token", sb.EnvdAccessToken)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(respBody))}
	}
	return respBody, nil
}

func envdBase(sb Sandbox) string {
	// An operator-supplied sandbox origin wins: self-hosted E2B serves envd
	// through a client proxy on a different port than the control API and
	// returns no Domain, so the APIBase fallback below would 404.
	if base := strings.TrimSpace(sb.SandboxBase); base != "" {
		if strings.Contains(base, "://") {
			return strings.TrimRight(base, "/")
		}
		return "https://" + strings.TrimRight(base, "/")
	}
	domain := strings.TrimSpace(sb.Domain)
	if domain != "" {
		if strings.Contains(domain, "://") {
			return strings.TrimRight(domain, "/")
		}
		domain = strings.TrimRight(domain, "/")
		// The provider returns a base domain, not an origin. E2B's SDK routes
		// a supported sandbox domain through the shared sandbox host and any
		// other domain through the per-sandbox host.
		if supportedSandboxDomain(domain) {
			return "https://sandbox." + domain
		}
		return "https://" + envdPort + "-" + sb.ID + "." + domain
	}
	parsed, err := url.Parse(sb.APIBase)
	if err != nil || parsed.Hostname() == "" {
		return "https://sandbox.e2b.app"
	}
	host := parsed.Hostname()
	if host == "api.e2b.app" || strings.HasSuffix(host, ".e2b.app") {
		return "https://sandbox.e2b.app"
	}
	return strings.TrimRight(sb.APIBase, "/")
}

// supportedSandboxDomain mirrors the E2B SDK's SUPPORTED_SANDBOX_DOMAINS: a
// returned domain in this set is served by the shared sandbox host, so the
// base origin is sandbox.<domain> rather than <domain>.
func supportedSandboxDomain(domain string) bool {
	switch domain {
	case "e2b.app", "e2b.dev", "e2b.pro",
		"e2b-staging.dev", "e2b-tango.dev", "e2b-juliett.dev",
		"foxtrot-2.e2b.dev":
		return true
	}
	return false
}

func (c *Client) openProcessStream(ctx context.Context, sb Sandbox, path string, messages []any) (<-chan ProcEvent, error) {
	var body bytes.Buffer
	if err := writeConnectFrames(&body, messages...); err != nil {
		return nil, err
	}
	endpoint := envdBase(sb) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("E2b-Sandbox-Id", sb.ID)
	req.Header.Set("E2b-Sandbox-Port", envdPort)
	req.Header.Set("X-Access-Token", sb.EnvdAccessToken)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(respBody))}
	}
	out := make(chan ProcEvent, 16)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		for {
			frame, err := readConnectFrame(resp.Body)
			if err != nil {
				if err != io.EOF && ctx.Err() == nil {
					out <- ProcEvent{Err: err}
				}
				return
			}
			if err := frame.endError(); err != nil {
				out <- ProcEvent{Err: err}
				return
			}
			if frame.flags&connectFlagEnd != 0 {
				return
			}
			ev, ok := decodeProcEvent(frame.payload)
			if !ok {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case out <- ev:
			}
		}
	}()
	return out, nil
}

func decodeProcEvent(payload []byte) (ProcEvent, bool) {
	var raw struct {
		Event *struct {
			Start *struct {
				Pid int `json:"pid"`
			} `json:"start"`
			Data *struct {
				Stdout string `json:"stdout"`
				Stderr string `json:"stderr"`
			} `json:"data"`
			End *struct {
				ExitCode int    `json:"exitCode"`
				Error    string `json:"error"`
			} `json:"end"`
		} `json:"event"`
		Start *struct {
			Pid int `json:"pid"`
		} `json:"start"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return ProcEvent{}, false
	}
	ev := ProcEvent{}
	if raw.Event != nil && raw.Event.Start != nil {
		ev.PID = raw.Event.Start.Pid
	}
	if raw.Start != nil && ev.PID == 0 {
		ev.PID = raw.Start.Pid
	}
	if raw.Event != nil && raw.Event.Data != nil {
		ev.Stdout = decodeProcessBytes(raw.Event.Data.Stdout)
		ev.Stderr = decodeProcessBytes(raw.Event.Data.Stderr)
	}
	if raw.Event != nil && raw.Event.End != nil {
		code := raw.Event.End.ExitCode
		ev.ExitCode = &code
		if raw.Event.End.Error != "" {
			ev.Err = fmt.Errorf("%s", raw.Event.End.Error)
		}
	}
	if ev.PID == 0 && ev.Stdout == "" && ev.Stderr == "" && ev.ExitCode == nil && ev.Err == nil {
		return ProcEvent{}, false
	}
	return ev, true
}

func decodeProcessBytes(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return value
	}
	return string(decoded)
}
