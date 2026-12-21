package main

import (
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/openai"
)

func newAgent(modelName string, streaming bool) *llmagent.LLMAgent {
	maxTokens := 1200
	temperature := 0.2
	return llmagent.New(
		agentName,
		llmagent.WithModel(openai.New(modelName)),
		llmagent.WithInstruction("You are a helpful support assistant."),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   &maxTokens,
			Temperature: &temperature,
			Stream:      streaming,
		}),
	)
}
