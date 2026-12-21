package main

import (
	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/openai"
)

func newContextMessageAgent(modelName string, stream bool) agent.Agent {
	genCfg := model.GenerationConfig{
		MaxTokens:   intPtr(512),
		Temperature: floatPtr(0.0),
		Stream:      stream,
	}
	return llmagent.New(
		"contextmessage-agent",
		llmagent.WithModel(openai.New(modelName)),
		llmagent.WithInstruction("You are a helpful assistant that can answer questions."),
		llmagent.WithDescription("Assistant agent demonstrating context message for evaluation workflow."),
		llmagent.WithGenerationConfig(genCfg),
	)
}

func intPtr(v int) *int {
	return &v
}

func floatPtr(v float64) *float64 {
	return &v
}
