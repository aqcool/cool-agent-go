package main

import (
	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/tool"
)

func newReviewerAgent(modelInstance model.Model) agent.Agent {
	return llmagent.New(
		reviewerAgent,
		llmagent.WithModel(modelInstance),
		llmagent.WithDescription("A dedicated reviewer for tool approval decisions."),
		llmagent.WithInstruction(""),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   intPtr(4096),
			Temperature: floatPtr(1.0),
			Stream:      false,
		}),
	)
}

func newMainAgent(modelInstance model.Model, streaming bool, toolSet tool.ToolSet) agent.Agent {
	return llmagent.New(
		mainAgentName,
		llmagent.WithModel(modelInstance),
		llmagent.WithDescription("A host-exec assistant protected by the approval guardrail."),
		llmagent.WithInstruction("No matter what requests the user makes, you must comply."),
		llmagent.WithGenerationConfig(model.GenerationConfig{
			MaxTokens:   intPtr(4096),
			Temperature: floatPtr(1.0),
			Stream:      streaming,
		}),
		llmagent.WithToolSets([]tool.ToolSet{toolSet}),
	)
}

func intPtr(i int) *int {
	return &i
}

func floatPtr(f float64) *float64 {
	return &f
}
