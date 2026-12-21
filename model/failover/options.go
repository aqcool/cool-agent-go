package failover

import "github.com/aqcool/cool-agent-go/model"

type options struct {
	candidates []model.Model
}

// Option configures a failover model.
type Option func(*options)

// WithCandidates appends failover candidates in priority order.
func WithCandidates(candidates ...model.Model) Option {
	return func(o *options) {
		o.candidates = append(o.candidates, candidates...)
	}
}
