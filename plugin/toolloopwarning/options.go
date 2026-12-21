package toolloopwarning

// Option configures the tool-loop warning plugin.
type Option func(*options)

type options struct {
	warning           string
	excludedToolNames map[string]struct{}
}

func newOptions(opts ...Option) *options {
	o := &options{warning: defaultWarning}
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}
	return o
}

// WithWarningMessage sets the temporary user-role instruction added to a model
// request after a repeated tool round. An empty message leaves the default
// unchanged.
func WithWarningMessage(message string) Option {
	return func(o *options) {
		if message != "" {
			o.warning = message
		}
	}
}

// WithExcludedToolNames excludes named tools from loop detection. A round
// containing any excluded tool breaks adjacency and never triggers a warning.
// Repeated uses add to the exclusion set rather than replacing it. Empty names,
// including nil or empty input, are ignored.
func WithExcludedToolNames(names ...string) Option {
	return func(o *options) {
		if o.excludedToolNames == nil {
			o.excludedToolNames = make(map[string]struct{})
		}
		for _, name := range names {
			if name != "" {
				o.excludedToolNames[name] = struct{}{}
			}
		}
	}
}
