package blobstore

import (
	"errors"
	"io"
	"time"
)

// remoteObject lets S3 and R2 serve byte ranges through http.ServeContent.
// Seek doesn't open a network stream until the next Read.
type remoteObject struct {
	openRange func(offset int64) (io.ReadCloser, error)
	size      int64
	modTime   time.Time
	pos       int64
	body      io.ReadCloser
}

func (o *remoteObject) Read(p []byte) (int, error) {
	if o.pos >= o.size {
		return 0, io.EOF
	}
	if o.body == nil {
		body, err := o.openRange(o.pos)
		if err != nil {
			return 0, err
		}
		o.body = body
	}
	n, err := o.body.Read(p)
	o.pos += int64(n)
	if err == io.EOF {
		_ = o.body.Close()
		o.body = nil
		if o.pos >= o.size {
			return n, io.EOF
		}
		if n == 0 {
			return 0, io.ErrUnexpectedEOF
		}
		return n, nil
	}
	return n, err
}

func (o *remoteObject) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = o.pos + offset
	case io.SeekEnd:
		next = o.size + offset
	default:
		return 0, errors.New("invalid seek whence")
	}
	if next < 0 {
		return 0, errors.New("cannot seek before start of object")
	}
	if next != o.pos {
		if o.body != nil {
			_ = o.body.Close()
			o.body = nil
		}
		o.pos = next
	}
	return o.pos, nil
}

func (o *remoteObject) Close() error {
	if o.body == nil {
		return nil
	}
	err := o.body.Close()
	o.body = nil
	return err
}

func (o *remoteObject) Size() int64        { return o.size }
func (o *remoteObject) ModTime() time.Time { return o.modTime }
