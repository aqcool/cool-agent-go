// Package metrics defines metric name constants following OpenTelemetry semantic conventions.
package metrics

const (
	// KeyGenAITokenType represents the type of token.
	KeyGenAITokenType = "gen_ai.token.type" // #nosec G101 - this is a metric key name, not a credential.
	// KeyCoolAgentGoInputTokenType represents the type of input token.
	KeyCoolAgentGoInputTokenType = "input" // #nosec G101 - this is a metric key name, not a credential.
	// KeyCoolAgentGoOutputTokenType represents the type of output token.
	KeyCoolAgentGoOutputTokenType = "output" // #nosec G101 - this is a metric key name, not a credential.
	// KeyCoolAgentGoInputCachedTokenType represents the cached portion of input(prompt) tokens.
	KeyCoolAgentGoInputCachedTokenType = "input_cached" // #nosec G101 - this is a metric key name, not a credential.
	// KeyCoolAgentGoInputCacheReadTokenType represents tokens read from prompt cache (Anthropic).
	KeyCoolAgentGoInputCacheReadTokenType = "input_cache_read" // #nosec G101 - this is a metric key name, not a credential.
	// KeyCoolAgentGoInputCacheCreationTokenType represents tokens used to create prompt cache (Anthropic).
	KeyCoolAgentGoInputCacheCreationTokenType = "input_cache_creation" // #nosec G101 - this is a metric key name, not a credential.
	// KeyCoolAgentGoStream represents the stream of the response.
	KeyCoolAgentGoStream = "cool_agent_go.is_stream" // #nosec G101 - this is a metric key name, not a credential.
	// KeyMetricName represents the name of the metric.
	KeyMetricName = "metric.name"

	/////////////// client ////////////////////////

	// MetricGenAIClientTokenUsage represents the usage of client token.
	MetricGenAIClientTokenUsage = "gen_ai.client.token.usage" // #nosec G101 - this is a metric key name, not a credential.
	// MetricCoolAgentGoClientInputTokenUsage represents the usage of input token.
	MetricCoolAgentGoClientInputTokenUsage = "cool_agent_go.client.input_token.usage" // #nosec G101 - this is a metric key name, not a credential.
	// MetricCoolAgentGoClientOutputTokenUsage represents the usage of output token.
	MetricCoolAgentGoClientOutputTokenUsage = "cool_agent_go.client.output_token.usage" // #nosec G101 - this is a metric key name, not a credential.

	// MetricGenAIClientOperationDuration represents the duration of client operation.
	MetricGenAIClientOperationDuration = "gen_ai.client.operation.duration"
	// MetricGenAIWorkflowElapsedTime represents workflow elapsed time between two lifecycle points.
	MetricGenAIWorkflowElapsedTime = "gen_ai.workflow.elapsed_time"
	// KeyGenAIWorkflowElapsedFrom represents the lifecycle point elapsed time is measured from.
	KeyGenAIWorkflowElapsedFrom = "gen_ai.workflow.elapsed.from"
	// KeyGenAIWorkflowElapsedTo represents the lifecycle point elapsed time is measured to.
	KeyGenAIWorkflowElapsedTo = "gen_ai.workflow.elapsed.to"
	// ValueGenAIWorkflowElapsedFromRootWorkflowStart represents the root workflow start point.
	ValueGenAIWorkflowElapsedFromRootWorkflowStart = "root_workflow.start"
	// ValueGenAIWorkflowElapsedToCurrentWorkflowEnd represents the current workflow end point.
	ValueGenAIWorkflowElapsedToCurrentWorkflowEnd = "current_workflow.end"
	// MetricCoolAgentGoClientTimeToFirstToken represents the time to first token for client.
	// Note: This metric will be reported alongside MetricGenAIServerTimeToFirstToken with the same value.
	MetricCoolAgentGoClientTimeToFirstToken = "cool_agent_go.client.time_to_first_token" // #nosec G101 - this is a metric key name, not a credential.
	// MetricCoolAgentGoClientTimePerOutputToken represents the time per output token for client.
	MetricCoolAgentGoClientTimePerOutputToken = "cool_agent_go.client.time_per_output_token" // #nosec G101 - this is a metric key name, not a credential.
	// MetricCoolAgentGoClientOutputTokenPerTime represents the output token per time for client.
	MetricCoolAgentGoClientOutputTokenPerTime = "cool_agent_go.client.output_token_per_time" // #nosec G101 - this is a metric key name, not a credential.

	// MetricCoolAgentGoClientRequestCnt represents the request count for client.
	MetricCoolAgentGoClientRequestCnt = "cool_agent_go.client.request_cnt"

	////////////////////////// server ////////////////////////

	// MetricGenAIServerRequestDuration represents the duration of server request.
	MetricGenAIServerRequestDuration = "gen_ai.server.request.duration"
	// MetricGenAIServerTimeToFirstToken represents the time to first token for server.
	MetricGenAIServerTimeToFirstToken = "gen_ai.server.time_to_first_token" // #nosec G101 - this is a metric key name, not a credential.
	// MetricGenAIServerTimePerOutputToken represents the time per output token for server.
	MetricGenAIServerTimePerOutputToken = "gen_ai.server.time_per_output_token" // #nosec G101 - this is a metric key name, not a credential.

	////////////////////////// meters ////////////////////////

	// MeterNameChat is the meter name for chat operations.
	MeterNameChat = "cool_agent_go.internal.chat"
	// MeterNameExecuteTool is the meter name for tool execution operations.
	MeterNameExecuteTool = "cool_agent_go.internal.execute_tool"
	// MeterNameWorkflow is the meter name for workflow execution operations.
	MeterNameWorkflow = "cool_agent_go.internal.workflow"
	// MeterNameInvokeAgent is the meter name for invoke agent operations.
	MeterNameInvokeAgent = "cool_agent_go.internal.invoke_agent"
)
