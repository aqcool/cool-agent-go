//
// Tencent is pleased to support the open source community by making
// trpc-agent-go available.
//
// Copyright (C) 2025 Tencent.  All rights reserved.
//
// trpc-agent-go is licensed under the Apache License Version 2.0.
//

package main

import (
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model/openai"
	"github.com/aqcool/cool-agent-go/plugin/messagemerger"
	"github.com/aqcool/cool-agent-go/runner"
)

func newRunner() runner.Runner {
	modelInstance := openai.New(*modelName)
	agentInstance := llmagent.New(
		agentName,
		llmagent.WithModel(modelInstance),
		llmagent.WithInstruction(
			"Provide a concise travel answer based on the conversation context.",
		),
	)
	return runner.NewRunner(
		appName,
		agentInstance,
		runner.WithPlugins(
			messagemerger.New(),
		),
	)
}
