//go:build !windshift_static_specs

package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

// PublicV2Digest identifies the canonical bytes on both v2 mounts.
func PublicV2Digest() string {
	sum := sha256.Sum256(V2SpecJSON)
	return hex.EncodeToString(sum[:])
}

func WriteV1(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write(SpecJSON)
}

func WriteV2(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write(V2SpecJSON)
}
