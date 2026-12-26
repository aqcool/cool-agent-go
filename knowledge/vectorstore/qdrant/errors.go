package qdrant

import (
	"errors"
	"fmt"
)

// Sentinel errors for Qdrant operations.
// Qdrant 操作的哨兵错误。
var (
	ErrNotFound           = errors.New("qdrant: not found")
	ErrInvalidInput       = errors.New("qdrant: invalid input")
	ErrInvalidConfig      = errors.New("qdrant: invalid configuration")
	ErrConnectionFailed   = errors.New("qdrant: connection failed")
	ErrCollectionMismatch = errors.New("qdrant: collection configuration mismatch")
	ErrInvalidFilter      = errors.New("qdrant: invalid filter")
)

// Input validation errors.
// 输入校验错误。
var (
	errDocumentRequired   = fmt.Errorf("%w: document is required", ErrInvalidInput)
	errDocumentIDRequired = fmt.Errorf("%w: document ID is required", ErrInvalidInput)
	errIDRequired         = fmt.Errorf("%w: id is required", ErrInvalidInput)
	errQueryRequired      = fmt.Errorf("%w: query is required", ErrInvalidInput)
	errEmbeddingRequired  = fmt.Errorf("%w: embedding is required", ErrInvalidInput)
	errVectorRequired     = fmt.Errorf("%w: vector is required for vector search", ErrInvalidInput)
	errQueryTextRequired  = fmt.Errorf("%w: query text is required for keyword search", ErrInvalidInput)
)

// ErrUnsupportedSearchMode is returned when a search mode is not supported by Qdrant.
// Qdrant 不支持指定搜索模式时返回此错误。
var ErrUnsupportedSearchMode = errors.New("qdrant: unsupported search mode")
