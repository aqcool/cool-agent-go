package codeact_test

import "github.com/aqcool/cool-agent-go/codeexecutor/codeact"

// Keep the original positional literal source-compatible.
var _ codeact.Runtime = codeact.LocalRunner{"python3"}
