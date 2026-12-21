//go:build !cgo

package main

import (
	"context"
	"errors"
)

func run(ctx context.Context) error {
	_ = ctx
	return errors.New("the jieba example requires cgo; rebuild with CGO_ENABLED=1")
}
