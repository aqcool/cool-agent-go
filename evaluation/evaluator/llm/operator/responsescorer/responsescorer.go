//
// Tencent is pleased to support the open source community by making trpc-agent-go available.
//
// Copyright (C) 2025 Tencent.  All rights reserved.
//
// trpc-agent-go is licensed under the Apache License Version 2.0.
//
//

// Package responsescorer extracts numeric scores from judge model outputs.
package responsescorer

import (
	"context"

	"github.com/aqcool/cool-agent-go/evaluation/evaluator"
	"github.com/aqcool/cool-agent-go/evaluation/metric"
	"github.com/aqcool/cool-agent-go/model"
)

// ResponseScorer defines the interface for scoring judge responses.
type ResponseScorer interface {
	// ScoreBasedOnResponse extracts a score from the judge response.
	ScoreBasedOnResponse(ctx context.Context, resp *model.Response,
		evalMetric *metric.EvalMetric) (*evaluator.ScoreResult, error)
}
