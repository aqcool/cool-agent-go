// Package original handles delivery of validated originals from source handlers.
package original

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// IsNilReader detects nil streams, including typed nils, before reading or closing.
func IsNilReader(r io.Reader) bool {
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

// Deliver selects a parser and saves r before yielding item. A nil r means
// the handler has already authorized item.URI and supplied its optional hash.
func Deliver(ctx context.Context, scope store.Scope, item store.NewItem, info source.FileInfo, r io.Reader,
	save source.OriginalSaver, selectParser source.ParserSelector, yield func(source.Material) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key, err := selectParser(ctx, scope, info)
	if err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" {
		return errors.New("empty parser key")
	}
	if r != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		item.URI, item.ContentHash, err = save(ctx, scope, info, r)
		if err != nil {
			return err
		}
		if strings.TrimSpace(item.URI) == "" {
			return errors.New("empty saved original URI")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	item.ContentType = info.ContentType
	return yield(source.Material{Item: item, Parser: key})
}
