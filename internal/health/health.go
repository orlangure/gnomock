// Package health includes common health check functions to use in other
// packages.
package health

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// HTTPGet returns no error when a request to the provided address (host:port)
// completes with a status < 400 (Bad Request).
func HTTPGet(ctx context.Context, addr string) error {
	if !strings.HasPrefix(addr, "http://") {
		addr = fmt.Sprintf("http://%s", addr)
	}

	r, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil) // nolint:gosec
	if err != nil {
		return err
	}

	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}

	defer func() {
		_ = res.Body.Close()
	}()

	if res.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("unexpected response code: %d", res.StatusCode)
	}

	return nil
}

// Unrecoverable marks err as a healthcheck failure that waiting can't fix,
// for example a version the preset doesn't support. Gnomock stops waiting for
// the container as soon as its healthcheck returns such an error. A nil err
// stays nil.
func Unrecoverable(err error) error {
	if err == nil {
		return nil
	}

	return unrecoverableError{err}
}

// IsUnrecoverable reports whether err, or an error it wraps, was marked with
// Unrecoverable.
func IsUnrecoverable(err error) bool {
	var target unrecoverableError

	return errors.As(err, &target)
}

type unrecoverableError struct {
	error
}

func (e unrecoverableError) Unwrap() error {
	return e.error
}
