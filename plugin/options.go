package plugin

import (
	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/log"
)

// WithPlugins registers plugins for one runner.Run call.
func WithPlugins(plugins ...Plugin) agent.RunOption {
	copied := append([]Plugin(nil), plugins...)
	return func(opts *agent.RunOptions) {
		manager, err := NewManager(copied...)
		if err != nil {
			log.Errorf("configure run plugins failed: %v", err)
			return
		}
		opts.Plugins = append(opts.Plugins, manager)
	}
}
