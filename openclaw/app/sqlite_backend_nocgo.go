//go:build !cgo

package app

import (
	"errors"
	"strings"

	"github.com/aqcool/cool-agent-go/session"

	"github.com/aqcool/cool-agent-go/openclaw/registry"
)

func newSQLiteSessionBackend(
	_ registry.SessionDeps,
	spec registry.SessionBackendSpec,
) (session.Service, error) {
	var cfg sqliteSessionConfig
	if err := registry.DecodeStrict(spec.Config, &cfg); err != nil {
		return nil, err
	}
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		dsn = strings.TrimSpace(cfg.Path)
	}
	if dsn == "" {
		return nil, errors.New(sqliteSessionConfigErrMissingPath)
	}
	return nil, errors.New(sqliteSessionBackendErrCgoRequired)
}
