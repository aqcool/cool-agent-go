package original

import (
	"errors"
	"io"
)

// RemoteError hides credentials and signed URLs while preserving errors.Is.
func RemoteError(operation string, cause error) error {
	return remoteError{operation, cause}
}

type remoteError struct {
	op    string
	cause error
}

func (e remoteError) Error() string { return e.op + " failed" }

func (e remoteError) Is(target error) bool { return errors.Is(e.cause, target) }

// RemoteReader hides download errors before they reach the original saver.
type RemoteReader struct {
	Operation string
	Body      io.Reader
}

func (r RemoteReader) Read(p []byte) (int, error) {
	n, err := r.Body.Read(p)
	if err != nil && err != io.EOF {
		return n, RemoteError(r.Operation, err)
	}
	return n, err
}
