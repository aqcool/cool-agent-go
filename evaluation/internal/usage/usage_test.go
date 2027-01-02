package usage

import (
	"testing"

	"github.com/aqcool/cool-agent-go/model"
	"github.com/stretchr/testify/require"
)

func TestAdd(t *testing.T) {
	src := &model.Usage{
		PromptTokens:     2,
		CompletionTokens: 3,
		TotalTokens:      5,
		PromptTokensDetails: model.PromptTokensDetails{
			CachedTokens:        1,
			CacheCreationTokens: 2,
			CacheReadTokens:     3,
		},
		CompletionTokensDetails: model.CompletionTokensDetails{ReasoningTokens: 4},
		TimingInfo:              &model.TimingInfo{},
	}
	got := Add(nil, src)
	require.Equal(t, &model.Usage{
		PromptTokens:     2,
		CompletionTokens: 3,
		TotalTokens:      5,
		PromptTokensDetails: model.PromptTokensDetails{
			CachedTokens:        1,
			CacheCreationTokens: 2,
			CacheReadTokens:     3,
		},
		CompletionTokensDetails: model.CompletionTokensDetails{ReasoningTokens: 4},
	}, got)
	require.NotSame(t, src, got)
	require.NotSame(t, src.TimingInfo, got.TimingInfo)

	Add(got, &model.Usage{PromptTokens: 7, CompletionTokens: 11, TotalTokens: 18})
	require.Equal(t, 9, got.PromptTokens)
	require.Equal(t, 14, got.CompletionTokens)
	require.Equal(t, 23, got.TotalTokens)
	require.Same(t, got, Add(got, &model.Usage{TimingInfo: &model.TimingInfo{}}))
}

func TestAddWhileTelemetryUpdatesTiming(t *testing.T) {
	timing := &model.TimingInfo{}
	src := &model.Usage{
		TotalTokens:           5,
		PromptCacheAccounting: model.PromptCacheAccountingInclusive,
		TimingInfo:            timing,
	}
	// A later model call can update the same timing while evaluation
	// aggregates the first response. Run with -race to catch any read.
	done := make(chan struct{})
	go func() {
		timing.ReasoningDuration = 1
		close(done)
	}()
	got := Add(nil, src)
	<-done

	require.Equal(t, 5, got.TotalTokens)
	require.Equal(t, src.PromptCacheAccounting, got.PromptCacheAccounting)
	require.Nil(t, got.TimingInfo)
	require.Same(t, timing, src.TimingInfo)
}

func TestClone(t *testing.T) {
	original := &model.Usage{TimingInfo: &model.TimingInfo{FirstTokenDuration: 1}}
	cloned := Clone(original)
	require.Equal(t, original, cloned)
	require.NotSame(t, original, cloned)
	require.NotSame(t, original.TimingInfo, cloned.TimingInfo)
}
