// Package clienthelper contains small helpers shared by agent-specific examples.
package clienthelper

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aqcool/cool-agent-go/agent/acpagent"
	"github.com/aqcool/cool-agent-go/event"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/runner"
)

// StringListFlag collects repeated string flag values.
type StringListFlag []string

// String implements flag.Value.
func (f *StringListFlag) String() string {
	return strings.Join(*f, " ")
}

// Set implements flag.Value.
func (f *StringListFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

// SelectAgentAuth selects the first advertised Agent Auth method.
func SelectAgentAuth(
	_ context.Context,
	challenge acpagent.AuthChallenge,
) (acpagent.AuthSelection, error) {
	for _, method := range challenge.Methods {
		if method.Type == acpagent.AuthMethodTypeAgent {
			return acpagent.AuthSelection{MethodID: method.ID}, nil
		}
	}
	return acpagent.AuthSelection{}, errors.New("no agent authentication method is available")
}

// RunOnce sends one prompt and prints the resulting events.
func RunOnce(
	ctx context.Context,
	r runner.Runner,
	userID string,
	sessionID string,
	prompt string,
) error {
	events, err := r.Run(ctx, userID, sessionID, model.NewUserMessage(prompt))
	if err != nil {
		return err
	}
	for evt := range events {
		if evt == nil {
			continue
		}
		if evt.Error != nil {
			fmt.Printf("Error: %s (%s)\n", evt.Error.Message, evt.Error.Type)
			continue
		}
		PrintToolCall(evt)
		if evt.IsFinalResponse() && len(evt.Choices) > 0 {
			fmt.Printf("Assistant: %s\n", strings.TrimSpace(evt.Choices[0].Message.Content))
		}
	}
	return nil
}

// PrintToolCall prints tool calls from one response event.
func PrintToolCall(evt *event.Event) {
	if !evt.IsToolCallResponse() || len(evt.Choices) == 0 {
		return
	}
	for _, call := range evt.Choices[0].Message.ToolCalls {
		arguments := strings.TrimSpace(string(call.Function.Arguments))
		if arguments == "" {
			fmt.Printf("Tool call: %s\n", call.Function.Name)
			continue
		}
		fmt.Printf("Tool call: %s args=%s\n", call.Function.Name, arguments)
	}
}
