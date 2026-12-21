package track

import (
	"context"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/aqcool/cool-agent-go/server/agui/aggregator"
	"github.com/stretchr/testify/require"
)

func TestOptionsWithAggregatorFactory(t *testing.T) {
	factoryCalled := false
	customFactory := func(ctx context.Context, opt ...aggregator.Option) aggregator.Aggregator {
		factoryCalled = true
		return aggregator.New(ctx, opt...)
	}

	opts := newOptions(
		WithAggregatorFactory(customFactory),
		WithAggregationOption(aggregator.WithEnabled(false)),
	)
	agg := opts.aggregatorFactory(context.Background(), opts.aggregationOption...)
	require.True(t, factoryCalled)
	events, err := agg.Append(context.Background(), aguievents.NewTextMessageContentEvent("msg", "hi"))
	require.NoError(t, err)
	require.Len(t, events, 1) // disabled aggregation should pass through.
}
