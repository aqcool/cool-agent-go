package dynamicworkflow_test

import "github.com/aqcool/cool-agent-go/tool/dynamicworkflow"

// Keep the original positional literal source-compatible.
var _ dynamicworkflow.Runtime = dynamicworkflow.LocalRunner{"python3"}
