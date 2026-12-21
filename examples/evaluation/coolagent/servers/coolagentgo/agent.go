package main

import (
	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/model"
)

const (
	appName          = "coolagent-travel-agent"
	agentInstruction = `You are a concise travel assistant.
Use this scenario when answering: Shanghai is sunny at 26C, festival events will be held downtown with likely traffic disruptions, and museum tickets are available with 25 seats left.
Answer the user's travel question with weather, alert, ticket availability, and practical advice.`
)

func newTravelAgent(m model.Model, stream bool) agent.Agent {
	genCfg := model.GenerationConfig{
		MaxTokens:   intPtr(512),
		Temperature: floatPtr(0),
		Stream:      stream,
	}
	return llmagent.New(
		appName,
		llmagent.WithModel(m),
		llmagent.WithDescription("Travel agent used by the Cool-Agent evaluation example."),
		llmagent.WithInstruction(agentInstruction),
		llmagent.WithGenerationConfig(genCfg),
	)
}

func intPtr(value int) *int {
	return &value
}

func floatPtr(value float64) *float64 {
	return &value
}
