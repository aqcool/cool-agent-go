package chunking

import "errors"

var (
	// ErrInvalidChunkSize indicates that the chunk size is invalid.
	// 表示分块大小无效。
	ErrInvalidChunkSize = errors.New("chunk size must be greater than 0")

	// ErrInvalidOverlap indicates that the overlap value is invalid.
	// 表示重叠量无效。
	ErrInvalidOverlap = errors.New("overlap must be non-negative")

	// ErrOverlapTooLarge indicates that the overlap is too large relative to chunk size.
	// 表示重叠量相对于分块大小过大。
	ErrOverlapTooLarge = errors.New("overlap must be less than chunk size")

	// ErrEmptyDocument indicates that the document has no content to chunk.
	// 表示文档没有可分块的内容。
	ErrEmptyDocument = errors.New("document content is empty")

	// ErrNilDocument indicates that a nil document was provided.
	// 表示传入了 nil 文档。
	ErrNilDocument = errors.New("document cannot be nil")
)
