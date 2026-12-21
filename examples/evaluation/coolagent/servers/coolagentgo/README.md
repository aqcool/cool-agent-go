# Go Cool-Agent Server

This is the Go candidate server for `examples/evaluation/coolagent`. It builds a real `llmagent`, uses `gpt-5.2` by default, and exposes the agent through `server/coolagent`.

## Run

```bash
cd examples/evaluation/coolagent/servers/coolagentgo
export OPENAI_API_KEY="your-api-key"
export OPENAI_BASE_URL="https://your-openai-compatible-endpoint/v1"
go run . -model "gpt-5.2"
```

`OPENAI_BASE_URL` is optional when the provider uses the default OpenAI endpoint.

The server listens on `http://127.0.0.1:8081/cool-agent/v1/apps/coolagent-travel-agent` by default. Its `/runs` response includes the native Cool-Agent execution trace when the client sends `executionTraceEnabled: true`.
