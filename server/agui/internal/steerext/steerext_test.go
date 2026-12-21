package steerext

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQueuedUserMessageWireValues(t *testing.T) {
	require.Equal(
		t,
		"cool_agent.steer.queued_user_message",
		QueuedUserMessageExtensionKey,
	)
	require.Equal(t, "consumed", QueuedUserMessageStatusConsumed)

	payload, err := json.Marshal(QueuedUserMessageMetadata{
		Status: QueuedUserMessageStatusConsumed,
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"consumed"}`, string(payload))
}
