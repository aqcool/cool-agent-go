// Package delivery carries backend execution details outside the queue payload.
package delivery

import "context"

type key struct{}
type info struct {
	id    string
	retry int
}

// WithRetry attaches the backend task ID and zero-based retry count.
func WithRetry(ctx context.Context, id string, retry int) context.Context {
	return context.WithValue(ctx, key{}, info{id, retry})
}

// Attempt returns a task ID and one-based attempt. A direct call has no ID.
func Attempt(ctx context.Context) (string, int) {
	v, _ := ctx.Value(key{}).(info)
	return v.id, v.retry + 1
}
