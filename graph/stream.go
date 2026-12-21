package graph

import (
	"context"
	"io"

	"github.com/aqcool/cool-agent-go/agent"
)

// OpenStreamWriter opens an invocation-scoped stream writer by name.
//
// Streams are ephemeral and are intended for in-graph node-to-node streaming.
func OpenStreamWriter(
	ctx context.Context,
	streamName string,
) (io.WriteCloser, error) {
	return agent.OpenStreamWriter(ctx, streamName)
}

// OpenStreamReader opens an invocation-scoped stream reader by name.
//
// Streams are ephemeral and are intended for in-graph node-to-node streaming.
func OpenStreamReader(
	ctx context.Context,
	streamName string,
) (io.ReadCloser, error) {
	return agent.OpenStreamReader(ctx, streamName)
}
