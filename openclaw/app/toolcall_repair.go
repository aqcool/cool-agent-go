package app

import (
	"context"

	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/openclaw/internal/gateway"
)

func appendToolCallArgumentsJSONRepairGatewayOption(
	opts []gateway.Option,
	enabled bool,
) []gateway.Option {
	return append(
		opts,
		gateway.WithRunOptionResolver(
			buildToolCallArgumentsJSONRepairRunOptionResolver(enabled),
		),
	)
}

func buildToolCallArgumentsJSONRepairRunOptionResolver(
	enabled bool,
) gateway.RunOptionResolver {
	return func(
		ctx context.Context,
		_ gateway.RunOptionInput,
	) (context.Context, []agent.RunOption, error) {
		return ctx, []agent.RunOption{
			agent.WithToolCallArgumentsJSONRepairEnabled(enabled),
		}, nil
	}
}
