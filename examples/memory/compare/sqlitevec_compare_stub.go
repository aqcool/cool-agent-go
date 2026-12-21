//go:build !cgo || !sqliteveccgo

package main

import (
	"context"
	"errors"

	"github.com/aqcool/cool-agent-go/memory"
)

const sqliteVecCompareUnavailableMessage = "" +
	"sqlitevec compare is unavailable in this build; use " +
	"CGO_ENABLED=1 with -tags sqliteveccgo on a system with " +
	"sqlite3 development headers and a C toolchain"

func createSQLiteVecService(
	ctx context.Context,
) (memory.Service, func(), error) {
	_ = ctx
	return nil, func() {}, errors.New(sqliteVecCompareUnavailableMessage)
}
