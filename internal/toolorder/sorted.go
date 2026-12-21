// Package toolorder provides deterministic ordering helpers for model tools.
package toolorder

import (
	"sort"

	"github.com/aqcool/cool-agent-go/tool"
)

// SortedTools returns tools in deterministic request order.
//
// Model adapters and telemetry both use this helper so the exported tool
// definitions match the order sent to model providers.
func SortedTools(tools map[string]tool.Tool) []tool.Tool {
	names := make([]string, 0, len(tools))
	for name, t := range tools {
		if t == nil || t.Declaration() == nil {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	result := make([]tool.Tool, 0, len(names))
	for _, name := range names {
		result = append(result, tools[name])
	}
	return result
}
