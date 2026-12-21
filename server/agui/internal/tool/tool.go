// Package tool defines AG-UI activity metadata for streamed tool results.
package tool

import (
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
)

const (
	// StreamingToolResultActivityType is the AG-UI activity type for streamed
	// partial tool-result chunks.
	StreamingToolResultActivityType = "tool.result.stream"
)

// IsStreamingToolResultActivityEvent reports whether the event is a synthetic
// activity event derived from partial tool-result chunks.
func IsStreamingToolResultActivityEvent(evt aguievents.Event) bool {
	switch e := evt.(type) {
	case *aguievents.ActivitySnapshotEvent:
		return e.ActivityType == StreamingToolResultActivityType
	case *aguievents.ActivityDeltaEvent:
		return e.ActivityType == StreamingToolResultActivityType
	default:
		return false
	}
}

// StreamingToolResultActivityMessageID returns the synthetic activity message ID
// for the tool call.
func StreamingToolResultActivityMessageID(toolCallID string) string {
	return "tool-result-activity-" + toolCallID
}
