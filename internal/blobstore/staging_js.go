package blobstore

import (
	"context"
	"crypto/rand"
	"errors"
	"io"

	"github.com/syumai/workers-go/cloudflare/r2"
)

// StageAttachment spools a bounded multipart file to a private, temporary
// object. Import IDs cannot address this prefix. The caller must close it.
func StageAttachment(ctx context.Context, src io.Reader) (Object, error) {
	store, err := NewR2("IMPORTS")
	if err != nil {
		return nil, err
	}
	b, ok := store.backend.(*r2Backend)
	if !ok {
		return nil, errors.New("missing R2 staging backend")
	}
	key := "attachment-staging/" + rand.Text()
	if err := b.streams.PutMultipart(key, &contextReader{ctx: ctx, reader: src}); err != nil {
		_ = b.bucket.Delete(key)
		return nil, err
	}
	obj, err := store.Open(ctx, key)
	if err != nil {
		_ = b.bucket.Delete(key)
		return nil, err
	}
	return &stagedAttachment{obj, b.bucket, key}, nil
}

type stagedAttachment struct {
	Object
	bucket *r2.Bucket
	key    string
}

func (f *stagedAttachment) Close() error {
	return errors.Join(f.Object.Close(), f.bucket.Delete(f.key))
}
