package registry

import operatorregistry "github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/registry"

// Option configures the evaluator registry.
type Option func(*options)

type options struct {
	llmOperatorRegistry operatorregistry.Registry
}

// WithLLMOperatorRegistry sets the operator registry used by the default template LLM evaluator.
func WithLLMOperatorRegistry(r operatorregistry.Registry) Option {
	return func(o *options) {
		o.llmOperatorRegistry = r
	}
}
