package main

import (
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/hedge"
	"github.com/aqcool/cool-agent-go/model/openai"
)

func newHedgeModel(config appConfig) (model.Model, error) {
	primary := openai.New(
		config.primaryModelName,
		openai.WithBaseURL(config.primaryBaseURL),
	)
	backup := openai.New(
		config.backupModelName,
		openai.WithBaseURL(config.backupBaseURL),
	)
	return hedge.New(
		hedge.WithName("hedge-chat-model"),
		hedge.WithCandidates(primary, backup),
		hedge.WithDelay(config.hedgeDelay),
	)
}
