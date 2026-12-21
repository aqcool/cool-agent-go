package xml

type options struct {
	ignore        bool
	valid         bool
	matchStrategy XMLMatchStrategy
	compare       CompareFunc
}

func newOptions(opt ...Option) *options {
	opts := &options{}
	for _, o := range opt {
		o(opts)
	}
	return opts
}

// Option configures XMLCriterion.
type Option func(*options)

// WithIgnore sets the ignore flag.
func WithIgnore(ignore bool) Option {
	return func(o *options) {
		o.ignore = ignore
	}
}

// WithValid sets the XML validity flag.
func WithValid(valid bool) Option {
	return func(o *options) {
		o.valid = valid
	}
}

// WithMatchStrategy sets the XML match strategy.
func WithMatchStrategy(matchStrategy XMLMatchStrategy) Option {
	return func(o *options) {
		o.matchStrategy = matchStrategy
	}
}

// WithCompare sets the custom compare function.
func WithCompare(compare CompareFunc) Option {
	return func(o *options) {
		o.compare = compare
	}
}
