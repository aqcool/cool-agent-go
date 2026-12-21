package judger

import "github.com/aqcool/cool-agent-go/model"

type options struct {
	structuredOutput *model.StructuredOutput
}

// Option configures the internal judge helper.
type Option func(*options)

func newOptions(opt ...Option) *options {
	opts := &options{}
	for _, o := range opt {
		o(opts)
	}
	return opts
}

// WithStructuredOutput sets the structured output schema for the judge request.
func WithStructuredOutput(out *model.StructuredOutput) Option {
	return func(opts *options) {
		opts.structuredOutput = out
	}
}
