package main

import (
	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/openai"
)

func newCandidateAgent(modelName string, maxTokens int, temperature float64, opts ...openai.Option) agent.Agent {
	return llmagent.New(
		"candidate-agent",
		llmagent.WithModel(openai.New(modelName, opts...)),
		llmagent.WithInstruction("You are a helpful assistant."),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   intPtr(maxTokens),
			Temperature: floatPtr(temperature),
			Stream:      true,
		}),
	)
}

func newJudgeAgent(modelName string, maxTokens int, opts ...openai.Option) agent.Agent {
	logprobs := true
	topLogprobs := 20
	return llmagent.New(
		"judge-agent",
		llmagent.WithModel(openai.New(modelName, opts...)),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   intPtr(maxTokens),
			Temperature: floatPtr(0),
			Logprobs:    &logprobs,
			TopLogprobs: &topLogprobs,
			Stream:      false,
		}),
	)
}

func intPtr(v int) *int {
	return &v
}

func floatPtr(v float64) *float64 {
	return &v
}
