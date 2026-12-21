package metric

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLocatorBuild(t *testing.T) {
	loc := &locator{}
	path := loc.Build("/tmp/base", "app", "set")
	assert.Equal(t, filepath.Join("/tmp/base", "app", "set"+defaultMetricsFileSuffix), path)
}
