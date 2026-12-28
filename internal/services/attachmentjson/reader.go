// Package attachmentjson checks JSON documents held in temporary storage.
package attachmentjson

import (
	"bytes"
	"encoding/json"
	"io"
)

// Document accepts one JSON object or array. The Worker build substitutes
// a streaming implementation for R2, including for individual large tokens.
func Document(src io.Reader) (bool, error) {
	data, err := io.ReadAll(src)
	if err != nil {
		return false, err
	}
	data = bytes.TrimSpace(data)
	return len(data) > 0 && (data[0] == '{' || data[0] == '[') && json.Valid(data), nil
}
