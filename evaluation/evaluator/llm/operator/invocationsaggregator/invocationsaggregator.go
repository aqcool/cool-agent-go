// Package invocationsaggregator defines strategies to roll up per-invocation scores.
package invocationsaggregator

import (
	"context"

	"github.com/aqcool/cool-agent-go/evaluation/evaluator"
	"github.com/aqcool/cool-agent-go/evaluation/metric"
)

// InvocationsAggregator defines the interface for aggregating invocation results.
type InvocationsAggregator interface {
	// AggregateInvocations aggregates per-invocation results into the final evaluation.
	AggregateInvocations(ctx context.Context, results []*evaluator.PerInvocationResult,
		evalMetric *metric.EvalMetric) (*evaluator.EvaluateResult, error)
}
