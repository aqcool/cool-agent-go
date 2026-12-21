//go:build !cgo || !sqliteveccgo

package util

import (
	"errors"

	"github.com/aqcool/cool-agent-go/memory"
)

const sqliteVecMemoryUnavailableMessage = "" +
	"sqlitevec memory is unavailable in this build; use " +
	"CGO_ENABLED=1 with -tags sqliteveccgo on " +
	"a system with sqlite3 development headers"

func newSQLiteVecMemoryService(
	cfg MemoryServiceConfig,
) (memory.Service, error) {
	_ = cfg
	return nil, errors.New(sqliteVecMemoryUnavailableMessage)
}
