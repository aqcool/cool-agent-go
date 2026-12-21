package main

import (
	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/openai"
)

func newTraceAgent(modelName string, stream bool) agent.Agent {
	genCfg := model.GenerationConfig{
		MaxTokens:   intPtr(512),
		Temperature: floatPtr(0.2),
		Stream:      stream,
	}

	return llmagent.New(
		"trace-agent",
		llmagent.WithModel(openai.New(modelName)),
		llmagent.WithInstruction("Answer the user concisely and accurately."),
		llmagent.WithDescription("A simple LLM agent used to create a real runner for trace evaluation examples."),
		llmagent.WithGenerationConfig(genCfg),
	)
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }
