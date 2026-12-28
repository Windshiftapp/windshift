// Package outbound configures the host-restricted HTTPS transport shared by the Workers.
package outbound

import (
	"net/http"
	"strings"

	"windshift/internal/utils"

	"github.com/syumai/workers-go/cloudflare"
)

// Fetch must return redirects to the Go client so CheckRedirect and the
// destination check below apply on every hop. A normal local installation
// has no integration services and cannot send requests to arbitrary hosts.
type serviceTransport struct {
	origins map[string]bool
	fetch   http.Transport
}

func (t *serviceTransport) HasService(host string) bool {
	return t.origins[host]
}

func (t *serviceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.User != nil || !t.HasService(req.URL.Host) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, utils.ErrBlockedSSRFAddr
	}
	out := req.Clone(req.Context())
	out.Header.Set("js.fetch:redirect", "manual")
	return t.fetch.RoundTrip(out)
}

// Configure installs the Worker transport before Windshift builds its HTTP clients.
func Configure() {
	transport := &serviceTransport{origins: make(map[string]bool)}
	for host := range strings.FieldsSeq(cloudflare.Getenv("SERVICE_HOSTS")) {
		transport.origins[host] = true
	}
	http.DefaultTransport = transport
}
