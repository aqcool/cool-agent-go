package app

import (
	"context"

	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/openclaw/delivery"
	"github.com/aqcool/cool-agent-go/openclaw/internal/gateway"
	internaloutbound "github.com/aqcool/cool-agent-go/openclaw/internal/outbound"
)

func buildDeliveryRunOptionResolver() gateway.RunOptionResolver {
	return func(
		ctx context.Context,
		input gateway.RunOptionInput,
	) (context.Context, []agent.RunOption, error) {
		target, ok, err := delivery.TargetFromRequestExtensions(
			input.Extensions,
		)
		if err != nil || !ok {
			return ctx, nil, nil
		}

		runtimeState := internaloutbound.RuntimeStateForTarget(
			internaloutbound.DeliveryTarget{
				Channel: target.Channel,
				Target:  target.Target,
			},
		)
		if len(runtimeState) == 0 {
			return ctx, nil, nil
		}

		return ctx, []agent.RunOption{
			agent.MergeRuntimeState(runtimeState),
		}, nil
	}
}
