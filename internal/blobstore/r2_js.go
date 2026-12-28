package blobstore

import (
	"context"
	"errors"
	"io"
	"io/fs"

	"github.com/syumai/workers-go/cloudflare/r2"
)

// NewR2 uses a bound bucket. No S3 endpoint or access key is needed.
func NewR2(binding string) (*Store, error) {
	bucket, err := r2.NewBucket(binding)
	if err != nil {
		return nil, err
	}
	streams, ok := any(bucket).(r2Streams)
	if !ok {
		return nil, errors.New("build Windshift with the Cloudflare streaming adapters")
	}
	return &Store{
		backend:  &r2Backend{bucket, streams},
		kind:     "r2",
		enabled:  true,
		describe: binding,
	}, nil
}

// The build-local extension in deploy/cloudflare/r2.go.tmpl adds range and
// fixed-length stream operations missing from workers-go's Bucket API.
type r2Streams interface {
	PutStream(string, io.ReadCloser, int64, *r2.PutOptions) error
	PutMultipart(string, io.Reader) error
	PutObject(string, *r2.Bucket, string, int64, *r2.PutOptions) error
	GetRange(string, int64) (*r2.Object, error)
	ListPage(string) (*r2.Objects, error)
}

type r2Backend struct {
	bucket  *r2.Bucket
	streams r2Streams
}

func checkR2Key(ctx context.Context, key string) error {
	if !fs.ValidPath(key) || key == "." {
		return ErrOutsideRoot
	}
	return ctx.Err()
}

// put confirms a lost R2 response by reservation and size, without
// replaying a consumed stream.
func (b *r2Backend) put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	if err := checkR2Key(ctx, key); err != nil {
		return err
	}
	opts := &r2.PutOptions{HTTPMetadata: r2.HTTPMetadata{ContentType: contentType}}
	id, _ := ctx.Value(uploadKey{}).(string)
	if id != "" {
		opts.CustomMetadata = map[string]string{"windshiftUpload": id}
	}
	err := b.write(ctx, key, r, size, opts)
	if err != nil && id != "" {
		obj, checkErr := b.bucket.Head(key)
		if checkErr == nil && obj != nil && int64(obj.Size) == size && obj.CustomMetadata["windshiftUpload"] == id {
			return nil
		}
	}
	return err
}

func (b *r2Backend) write(ctx context.Context, key string, r io.Reader, size int64, opts *r2.PutOptions) error {
	if source, ok := r.(*stagedAttachment); ok && source.Size() == size {
		if pos, err := source.Seek(0, io.SeekCurrent); err == nil && pos == 0 {
			if err := b.streams.PutObject(key, source.bucket, source.key, size, opts); err != nil {
				return err
			}
			_, err := source.Seek(size, io.SeekStart)
			return err
		}
	}
	body := io.NopCloser(&contextReader{ctx: ctx, reader: r})
	if size >= 0 {
		return b.streams.PutStream(key, body, size, opts)
	}
	_, err := b.bucket.Put(key, body, opts)
	return err
}

func (b *r2Backend) open(ctx context.Context, key string) (Object, error) {
	if err := checkR2Key(ctx, key); err != nil {
		return nil, err
	}
	obj, err := b.bucket.Head(key)
	if err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, ErrNotFound
	}
	return &remoteObject{
		size:    int64(obj.Size),
		modTime: obj.Uploaded,
		openRange: func(offset int64) (io.ReadCloser, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			part, err := b.streams.GetRange(key, offset)
			if err != nil {
				return nil, err
			}
			if part == nil || part.Body == nil {
				return nil, ErrNotFound
			}
			if body, ok := part.Body.(io.ReadCloser); ok {
				return body, nil
			}
			return io.NopCloser(part.Body), nil
		},
	}, nil
}

func (b *r2Backend) remove(ctx context.Context, key string) error {
	if err := checkR2Key(ctx, key); err != nil {
		return err
	}
	return b.bucket.Delete(key)
}

func (b *r2Backend) probe(ctx context.Context) error { return b.health(ctx) }

func (b *r2Backend) health(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := b.bucket.Head(".health")
	return err
}

func (b *r2Backend) usage(ctx context.Context) (int64, error) {
	var total int64
	var cursor string
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		page, err := b.streams.ListPage(cursor)
		if err != nil {
			return 0, err
		}
		for _, obj := range page.Objects {
			total += int64(obj.Size)
		}
		if !page.Truncated {
			return total, nil
		}
		if page.Cursor == "" || page.Cursor == cursor {
			return 0, errors.New("incomplete R2 inventory")
		}
		cursor = page.Cursor
	}
}
