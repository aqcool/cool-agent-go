package gemini

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/aqcool/cool-agent-go/model"
)

func TestGemini_MarksInclusivePromptCacheAccounting(t *testing.T) {
	m := &Model{name: "gemini-test"}
	u := m.completionUsageToModelUsage(&genai.GenerateContentResponseUsageMetadata{
		PromptTokenCount:        100,
		CandidatesTokenCount:    10,
		TotalTokenCount:         110,
		CachedContentTokenCount: 80,
	})
	require.NotNil(t, u)
	assert.Equal(t, model.PromptCacheAccountingInclusive, u.PromptCacheAccounting)

	acc := &Accumulator{}
	acc.Accumulate(&model.Response{Usage: u})
	acc.Accumulate(&model.Response{Usage: &model.Usage{}})
	final := acc.BuildResponse()
	require.NotNil(t, final.Usage)
	assert.Equal(t, 80, final.Usage.PromptTokensDetails.CachedTokens)
	assert.Equal(t, model.PromptCacheAccountingInclusive, final.Usage.PromptCacheAccounting)

	plain := m.completionUsageToModelUsage(&genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 10})
	assert.Equal(t, model.PromptCacheAccountingUnspecified, plain.PromptCacheAccounting)
}
