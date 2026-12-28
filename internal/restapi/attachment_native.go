//go:build !js

package restapi

import (
	"fmt"
	"io"
	"net/http"
)

func readAttachmentFile(r *http.Request, limit, memory int64) (*AttachmentFile, error) {
	//nolint:gosec // ReadAttachmentFile wraps the body in an http.MaxBytesReader.
	if err := r.ParseMultipartForm(memory); err != nil {
		return nil, err
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if header.Size > limit {
		return nil, ErrAttachmentSize
	}
	data := make([]byte, header.Size)
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAttachmentRead, err)
	}
	return &AttachmentFile{Name: header.Filename, Data: data}, nil
}
