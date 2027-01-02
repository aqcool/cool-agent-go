package transfer

import (
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/event"
	"github.com/aqcool/cool-agent-go/internal/state/afteragent"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/stretchr/testify/require"
)

func TestTransferMessageContext(t *testing.T) {
	_, ok := TransferMessageFromContext(context.Background())
	require.False(t, ok)
	ctx := ContextWithTransferMessage(context.Background(), "")
	message, ok := TransferMessageFromContext(ctx)
	require.True(t, ok)
	require.Empty(t, message)
	ctx = ContextWithTransferMessage(context.Background(), "handoff message")
	message, ok = TransferMessageFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, "handoff message", message)
}

func TestSyntheticCompletionEventMarker(t *testing.T) {
	require.False(t, IsSyntheticCompletionEvent(nil))
	require.NotPanics(t, func() {
		MarkSyntheticCompletionEvent(nil)
	})
	evt := event.New("invocation", "agent")
	require.False(t, IsSyntheticCompletionEvent(evt))
	MarkSyntheticCompletionEvent(evt)
	require.True(t, IsSyntheticCompletionEvent(evt))
	evt.Extensions[syntheticCompletionExtensionKey] = []byte(`"invalid"`)
	require.False(t, IsSyntheticCompletionEvent(evt))
}

func TestSwarmHandoffReplyPrecedence(t *testing.T) {
	root, member, target := agent.NewInvocation(), agent.NewInvocation(), agent.NewInvocation()
	replies := map[string]Reply{member.InvocationID: {EventID: "member"}}
	PropagateSwarmHandoff(root, member)
	require.Empty(t, FinalResponseEventID(root, replies))

	RecordHandoff(member, target)
	PropagateSwarmHandoff(root, member)
	replies = map[string]Reply{target.InvocationID: {EventID: "target"}}
	require.Equal(t, "target", FinalResponseEventID(root, replies))
	replies[member.InvocationID] = Reply{EventID: "summary"}
	require.Equal(t, "summary", FinalResponseEventID(root, replies))
	replies[member.InvocationID] = Reply{} // A filtered summary still supersedes the target.
	require.Empty(t, FinalResponseEventID(root, replies))
}

func TestFinalResponseEventIDPendingReplacement(t *testing.T) {
	for _, replacement := range []*model.Response{{Done: true}, {IsPartial: true}} {
		root, target := agent.NewInvocation(), agent.NewInvocation()
		target.SetState(afteragent.PendingReplacement, replacement)
		RecordHandoff(root, target)
		replies := map[string]Reply{target.InvocationID: {EventID: "draft", Original: replacement.Clone()}}
		require.Empty(t, FinalResponseEventID(root, replies))

		replies[target.InvocationID] = Reply{EventID: "restored", Original: replacement}
		require.Equal(t, "restored", FinalResponseEventID(root, replies))
		root.SetState(afteragent.PendingReplacement, replacement)
		require.Empty(t, FinalResponseEventID(root, replies))
	}
}

func TestFinalResponseEventIDFailedDelivery(t *testing.T) {
	root, target := agent.NewInvocation(), agent.NewInvocation()
	replies := map[string]Reply{target.InvocationID: {EventID: "draft"}}
	RecordHandoff(root, target)
	require.Equal(t, "draft", FinalResponseEventID(root, replies))

	root.SetState(afteragent.DeliveryFailed, true)
	require.Empty(t, FinalResponseEventID(root, replies))
	root.DeleteState(afteragent.DeliveryFailed)
	target.SetState(afteragent.DeliveryFailed, true)
	RecordHandoff(root, target)
	require.Empty(t, FinalResponseEventID(root, replies))
}
