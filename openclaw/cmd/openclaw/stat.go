package main

import (
	"strings"

	"github.com/aqcool/cool-agent-go/openclaw/internal/buildinfo"
)

const (
	releaseTagPrefix = "openclaw-"
)

func currentVersion() string {
	return buildinfo.CurrentVersion()
}

func normalizeReleaseVersion(raw string) string {
	version := strings.TrimSpace(raw)
	version = strings.TrimPrefix(version, releaseTagPrefix)
	if version == "" {
		return ""
	}
	if strings.HasPrefix(version, "v") {
		return version
	}
	return "v" + version
}

func releaseTagForVersion(version string) string {
	normalized := normalizeReleaseVersion(version)
	if normalized == "" {
		return ""
	}
	return releaseTagPrefix + normalized
}
