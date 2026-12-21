package s3

import "errors"

// Sentinel errors for S3 operations.
var (
	// ErrEmptyBucket is returned when the bucket name is not provided.
	ErrEmptyBucket = errors.New("s3: bucket cannot be empty")

	// ErrNotFound is returned when an object does not exist.
	ErrNotFound = errors.New("s3: object not found")

	// ErrAccessDenied is returned when access to an object is denied.
	ErrAccessDenied = errors.New("s3: access denied")

	// ErrBucketNotFound is returned when the bucket does not exist.
	ErrBucketNotFound = errors.New("s3: bucket not found")
)
