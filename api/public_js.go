//go:build windshift_static_specs

package api

import (
	"io"
	"mime"
	"net/http"
	"syscall/js"

	"github.com/syumai/workers-go/cloudflare"
	"github.com/syumai/workers-go/cloudflare/fetch"
)

// The Worker build hashes the same bytes it copies to Static Assets.
var v2Digest string

func PublicV2Digest() string { return v2Digest }

func WriteV1(w http.ResponseWriter, r *http.Request) {
	writeAsset(w, r, "/rest/api/v1/openapi.json")
}

func WriteV2(w http.ResponseWriter, r *http.Request) {
	writeAsset(w, r, "/rest/api/v2/openapi.json")
}

// Only the two public documents use this private binding. Build a fresh
// GET so browser cookies, authorization and range headers stay in Windshift.
func writeAsset(w http.ResponseWriter, r *http.Request, path string) {
	assets := cloudflare.GetBinding("ASSETS")
	if assets.Type() != js.TypeObject {
		unavailable(w)
		return
	}
	client := fetch.NewClient(fetch.WithBinding(assets)).HTTPClient(fetch.RedirectModeManual)
	//nolint:gocritic // workers-go converts even http.NoBody to a stream, which Fetch forbids on a GET.
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://assets.invalid"+path, nil)
	if err != nil {
		unavailable(w)
		return
	}
	// A missing or redirected asset must never fall through to another host.
	res, err := client.Transport.RoundTrip(req)
	if err != nil {
		unavailable(w)
		return
	}
	defer func() { _ = res.Body.Close() }()
	contentType, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || contentType != "application/json" {
		unavailable(w)
		return
	}
	_, _ = io.Copy(w, res.Body)
}

func unavailable(w http.ResponseWriter) {
	w.Header().Del("ETag")
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "API specification unavailable", http.StatusServiceUnavailable)
}
