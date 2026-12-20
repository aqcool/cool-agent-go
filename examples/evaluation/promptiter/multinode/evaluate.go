//
// Tencent is pleased to support the open source community by making trpc-agent-go available.
//
// Copyright (C) 2025 Tencent.  All rights reserved.
//
// trpc-agent-go is licensed under the Apache License Version 2.0.
//

package main

import (
	"fmt"
	"path/filepath"

	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/evaluation"
	"github.com/aqcool/cool-agent-go/evaluation/evalresult"
	evalresultlocal "github.com/aqcool/cool-agent-go/evaluation/evalresult/local"
	"github.com/aqcool/cool-agent-go/evaluation/evalset"
	evalsetlocal "github.com/aqcool/cool-agent-go/evaluation/evalset/local"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/registry"
	"github.com/aqcool/cool-agent-go/evaluation/metric"
	metriclocal "github.com/aqcool/cool-agent-go/evaluation/metric/local"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/runner"
)

func newSportsRecapEvaluator(candidateRunner runner.Runner, judgeRunner runner.Runner) (evaluation.AgentEvaluator, error) {
	agentEvaluator, err := evaluation.New(
		sportsRecapAgentName,
		candidateRunner,
		evaluation.WithEvalSetManager(evalsetlocal.New(evalset.WithBaseDir(*dataDir))),
		evaluation.WithMetricManager(metriclocal.New(
			metric.WithBaseDir(*dataDir),
			metric.WithLocator(sportsRecapMetricLocator{}),
		)),
		evaluation.WithEvalResultManager(evalresultlocal.New(evalresult.WithBaseDir(*outputDir))),
		evaluation.WithRegistry(registry.New()),
		evaluation.WithJudgeRunner(judgeRunner),
		evaluation.WithNumRuns(1),
	)
	if err != nil {
		return nil, fmt.Errorf("create evaluator: %w", err)
	}
	return agentEvaluator, nil
}

type sportsRecapMetricLocator struct{}

func (sportsRecapMetricLocator) Build(baseDir string, appName string, _ string) string {
	return filepath.Join(baseDir, appName, "sports-recap.metrics.json")
}

func newJudgeAgent(m model.Model) agent.Agent {
	return llmagent.New(
		"judge",
		llmagent.WithModel(m),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   intPtr(32768),
			Temperature: floatPtr(0.0),
			Stream:      false,
		}),
	)
}
