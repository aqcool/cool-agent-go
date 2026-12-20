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
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/failover"
	"github.com/aqcool/cool-agent-go/model/openai"
)

func newFailoverModel(config appConfig) (model.Model, error) {
	primary := openai.New(
		config.primaryModelName,
		openai.WithBaseURL(config.primaryBaseURL),
	)
	backup := openai.New(
		config.backupModelName,
		openai.WithBaseURL(config.backupBaseURL),
	)
	return failover.New(
		failover.WithCandidates(primary, backup),
	)
}
