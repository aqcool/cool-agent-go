package qdrant

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// retryConfig holds the configuration for retry operations.
// 保存重试配置。
type retryConfig struct {
	maxRetries     int           `desc:"最大重试次数"`
	baseRetryDelay time.Duration `desc:"基础重试间隔"`
	maxRetryDelay  time.Duration `desc:"最大重试间隔"`
}

// isTransientError checks if the error is a transient gRPC error that can be retried.
// 判断是否为可重试的瞬时 gRPC 错误。
func isTransientError(err error) bool {
	if err == nil {
		return false
	}
	st, ok := status.FromError(err)
	if !ok {
		return false
	}
	switch st.Code() {
	case codes.Unavailable, codes.ResourceExhausted, codes.Aborted, codes.DeadlineExceeded:
		return true
	default:
		return false
	}
}

// retry executes the operation with exponential backoff for transient errors.
// 出现瞬时错误时按指数退避重试操作。
func retry[T any](ctx context.Context, cfg retryConfig, op func() (T, error)) (T, error) {
	var result T
	var lastErr error

	for attempt := 0; attempt <= cfg.maxRetries; attempt++ {
		result, lastErr = op()
		if lastErr == nil {
			return result, nil
		}
		if !isTransientError(lastErr) {
			return result, lastErr
		}
		if attempt == cfg.maxRetries {
			break
		}
		delay := min(cfg.baseRetryDelay<<attempt, cfg.maxRetryDelay)
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(delay):
		}
	}
	return result, lastErr
}

// retryVoid executes a void operation with exponential backoff for transient errors.
// 对无返回值的操作按指数退避重试瞬时错误。
func retryVoid(ctx context.Context, cfg retryConfig, op func() error) error {
	_, err := retry(ctx, cfg, func() (struct{}, error) {
		return struct{}{}, op()
	})
	return err
}
