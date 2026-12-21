//go:build !cgo && openclaw_sqlitevec

package app

import (
	"errors"

	"github.com/aqcool/cool-agent-go/memory"
	"github.com/aqcool/cool-agent-go/openclaw/registry"
)

const sqliteVecMemoryBackendEnabled = false

func newSQLiteVecMemoryBackend(
	_ registry.MemoryDeps,
	spec registry.MemoryBackendSpec,
) (memory.Service, error) {
	var cfg sqliteVecMemoryConfig
	if err := registry.DecodeStrict(spec.Config, &cfg); err != nil {
		return nil, err
	}

	_, _, err := resolveSQLiteDSN(
		cfg.Path,
		cfg.DSN,
		sqliteVecMemoryConfigErrMissingPath,
	)
	if err != nil {
		return nil, err
	}
	return nil, errors.New(sqliteVecMemoryBackendErrCgoRequired)
}
