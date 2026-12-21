# Cool-Agent API Server

This example exposes a local `Cool Agent Go` agent through the `server/coolagent` HTTP server.

It registers one app named `calculator` and exposes:

- `GET /cool-agent/v1/apps/calculator/structure`
- `POST /cool-agent/v1/apps/calculator/runs`

## Run

From the `examples` module:

```bash
go run ./coolagent/server
```

Use a custom app name or base path when embedding the server behind another HTTP service:

```bash
go run ./coolagent/server \
  -app calculator \
  -base-path /cool-agent/v1/apps \
  -address 127.0.0.1:8080
```

The companion client example can call this server through `runner/coolagent`:

```bash
go run ./coolagent/client
```

## Fetch structure

```bash
curl -sS http://127.0.0.1:8080/cool-agent/v1/apps/calculator/structure
```

## Run

```bash
curl -sS http://127.0.0.1:8080/cool-agent/v1/apps/calculator/runs \
  -H 'Content-Type: application/json' \
  -d '{
    "session": {
      "userId": "alice",
      "sessionId": "demo-session"
    },
    "input": {
      "role": "user",
      "content": "Use the calculator to compute 12 * 7."
    },
    "runOptions": {
      "requestID": "demo-run-1",
      "executionTraceEnabled": true
    }
  }'
```

The model provider configuration follows the `model/openai` package defaults, such as `OPENAI_API_KEY` and compatible base URL environment variables.
