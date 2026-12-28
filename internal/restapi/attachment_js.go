package restapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"

	"windshift/internal/blobstore"
)

// Consume the entire multipart form before allowing a database write.
// A malformed part after the file must also invalidate this upload.
func readAttachmentFile(r *http.Request, limit, _ int64) (_ *AttachmentFile, err error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	var file AttachmentFile
	defer func() {
		if err != nil {
			file.Close()
		}
	}()
	const buffered = 256 << 10
	headers := 10000
	for count := 0; ; count++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if part.FileName() != "" {
			for _, values := range part.Header {
				headers -= len(values)
			}
		}
		if count >= 1000 || headers < 0 {
			return nil, multipart.ErrMessageTooLarge
		}
		if file.Name == "" && part.FormName() == "file" && part.FileName() != "" {
			file.Name = part.FileName()
			file.Data, err = io.ReadAll(io.LimitReader(part, buffered+1))
			if err != nil {
				return nil, err
			}
			if len(file.Data) > buffered {
				src := io.MultiReader(bytes.NewReader(file.Data), part)
				file.Staged, err = blobstore.StageAttachment(r.Context(), io.LimitReader(src, limit+1))
				if err != nil {
					if errors.Is(err, io.ErrUnexpectedEOF) || IsRequestBodyTooLarge(err) {
						return nil, err
					}
					return nil, fmt.Errorf("%w: %w", ErrAttachmentRead, err)
				}
				file.Data = nil
			}
		}
		if _, err := io.Copy(io.Discard, part); err != nil {
			return nil, err
		}
	}
	if file.Name == "" {
		return nil, http.ErrMissingFile
	}
	if file.Size() > limit {
		return nil, ErrAttachmentSize
	}
	return &file, nil
}
