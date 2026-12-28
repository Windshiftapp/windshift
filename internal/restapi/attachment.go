package restapi

import (
	"errors"
	"log/slog"
	"net/http"

	"windshift/internal/blobstore"
	"windshift/internal/services"
)

var (
	ErrAttachmentSize = errors.New("attachment exceeds the configured size limit")
	ErrAttachmentRead = errors.New("failed to read attachment")
)

// AttachmentFile holds the first file part. Large Worker uploads use a
// temporary object instead of a second copy of the form in the Go heap.
type AttachmentFile struct {
	Name   string
	Data   []byte
	Staged blobstore.Object
}

func (f *AttachmentFile) Size() int64 {
	if f.Staged != nil {
		return f.Staged.Size()
	}
	return int64(len(f.Data))
}

func (f *AttachmentFile) Close() {
	if f.Staged != nil {
		if err := f.Staged.Close(); err != nil {
			slog.Warn("failed to release staged attachment", "error", err)
		}
		f.Staged = nil
	}
}

// ReadAttachmentFile limits the complete request separately from the file.
// A zero memory threshold uses the request limit on native installations.
func ReadAttachmentFile(w http.ResponseWriter, r *http.Request, limit, memory int64) (*AttachmentFile, error) {
	maxBody := limit + services.AttachmentMultipartOverheadBytes
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if memory <= 0 {
		memory = maxBody
	}
	return readAttachmentFile(r, limit, memory)
}
