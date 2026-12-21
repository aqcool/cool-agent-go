package loss

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/aqcool/cool-agent-go/evaluation/workflow/promptiter"
)

func TestSeverityRank(t *testing.T) {
	assert.Equal(t, 0, SeverityRank(promptiter.LossSeverityP0))
	assert.Equal(t, 1, SeverityRank(promptiter.LossSeverityP1))
	assert.Equal(t, 2, SeverityRank(promptiter.LossSeverityP2))
	assert.Equal(t, 3, SeverityRank(promptiter.LossSeverityP3))
	assert.Equal(t, 4, SeverityRank(promptiter.LossSeverity("unknown")))
}
