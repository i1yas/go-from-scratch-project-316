package requester

import (
	"context"
	"io"
	"net/http"
)

type requesterBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *requesterBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()

	return err
}

func wrapBody(resp *http.Response, cancel context.CancelFunc) {
	if resp != nil {
		resp.Body = &requesterBody{
			ReadCloser: resp.Body,
			cancel:     cancel,
		}
	}
}
