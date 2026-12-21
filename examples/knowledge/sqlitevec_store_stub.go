//go:build !cgo || !sqliteveccgo

package util

import (
	"errors"

	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

const sqliteVecUnavailableMessage = "" +
	"sqlitevec is unavailable in this build; use " +
	"CGO_ENABLED=1 with -tags sqliteveccgo on " +
	"a system with sqlite3 development headers"

func newSQLiteVecStore() (vectorstore.VectorStore, error) {
	return nil, errors.New(sqliteVecUnavailableMessage)
}
