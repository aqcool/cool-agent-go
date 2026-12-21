package local

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCreateEvalCaseInferencePoolRejectsNonPositiveSize(t *testing.T) {
	_, err := createEvalCaseInferencePool(0)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "pool size must be greater than 0")
}
