package v2

import (
	"net/http"

	apispec "windshift/api"
)

func serveOpenAPI() Handler {
	etag := `"` + apispec.PublicV2Digest() + `"`
	return func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}
		w.Header().Set("Content-Type", "application/json")
		apispec.WriteV2(w, r)
		return nil
	}
}
