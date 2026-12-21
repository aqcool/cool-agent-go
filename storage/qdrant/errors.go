package qdrant

import "errors"

// Sentinel errors for the qdrant storage package.
var (
	ErrEmptyHost = errors.New("qdrant: host cannot be empty")
)
