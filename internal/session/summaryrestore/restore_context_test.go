package summaryrestore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFilterKeyContext(t *testing.T) {
	filterKey, ok := FilterKeyFromContext(nil)
	assert.False(t, ok)
	assert.Empty(t, filterKey)

	ctx := ContextWithFilterKey(nil, "")
	filterKey, ok = FilterKeyFromContext(ctx)
	assert.False(t, ok)
	assert.Empty(t, filterKey)

	ctx = ContextWithFilterKey(context.Background(), "app/branch")
	filterKey, ok = FilterKeyFromContext(ctx)
	assert.True(t, ok)
	assert.Equal(t, "app/branch", filterKey)
}
