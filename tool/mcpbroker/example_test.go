package mcpbroker

import (
	"fmt"
	"sort"

	"github.com/aqcool/cool-agent-go/agent/llmagent"
	mcpcfg "github.com/aqcool/cool-agent-go/tool/mcp"
)

func ExampleNew() {
	broker := New(
		WithServers(map[string]mcpcfg.ConnectionConfig{
			"local_stdio": {
				Command: "go",
				Args:    []string{"run", "./mcpserver"},
			},
		}),
		WithAllowAdHocHTTP(true),
	)

	agent := llmagent.New(
		"assistant",
		llmagent.WithTools(broker.Tools()),
	)

	names := make([]string, 0, len(agent.Tools()))
	for _, tl := range agent.Tools() {
		names = append(names, tl.Declaration().Name)
	}
	sort.Strings(names)
	fmt.Println(names)
	// Output: [mcp_call mcp_inspect_tools mcp_list_servers mcp_list_tools]
}
