//go:build !cgo

package app

import (
	"errors"

	"github.com/aqcool/cool-agent-go/memory"
	"github.com/aqcool/cool-agent-go/openclaw/registry"
)

func newSQLiteMemoryBackend(
	_ registry.MemoryDeps,
	spec registry.MemoryBackendSpec,
) (memory.Service, error) {
	var cfg sqliteMemoryConfig
	if err := registry.DecodeStrict(spec.Config, &cfg); err != nil {
		return nil, err
	}

	_, _, err := resolveSQLiteDSN(
		cfg.Path,
		cfg.DSN,
		sqliteMemoryConfigErrMissingPath,
	)
	if err != nil {
		return nil, err
	}
	return nil, errors.New(sqliteMemoryBackendErrCgoRequired)
}
