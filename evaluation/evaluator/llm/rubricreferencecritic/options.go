//
// Tencent is pleased to support the open source community by making trpc-agent-go available.
//
// Copyright (C) 2025 Tencent.  All rights reserved.
//
// trpc-agent-go is licensed under the Apache License Version 2.0.
//

package rubricreferencecritic

import (
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/invocationsaggregator"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/invocationsaggregator/average"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/messagesconstructor"
	rmessagesconstructor "github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/messagesconstructor/rubricreferencecritic"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/responsescorer"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/responsescorer/rubricscores"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/samplesaggregator"
	"github.com/aqcool/cool-agent-go/evaluation/evaluator/llm/operator/samplesaggregator/majorityvote"
)

type options struct {
	messagesConstructor   messagesconstructor.MessagesConstructor
	responsescorer        responsescorer.ResponseScorer
	samplesAggregator     samplesaggregator.SamplesAggregator
	invocationsAggregator invocationsaggregator.InvocationsAggregator
}

func newOptions(opt ...Option) *options {
	opts := &options{
		messagesConstructor:   rmessagesconstructor.New(),
		responsescorer:        rubricscores.New(),
		samplesAggregator:     majorityvote.New(),
		invocationsAggregator: average.New(),
	}
	for _, o := range opt {
		o(opts)
	}
	return opts
}

// Option customizes rubric reference critic evaluator dependencies.
type Option func(*options)

// WithMessagesConstructor sets the prompt builder for reference-aware rubric criticism.
func WithMessagesConstructor(messagesConstructor messagesconstructor.MessagesConstructor) Option {
	return func(o *options) {
		o.messagesConstructor = messagesConstructor
	}
}

// WithResponsescorer sets the response scorer implementation.
func WithResponsescorer(responsescorer responsescorer.ResponseScorer) Option {
	return func(o *options) {
		o.responsescorer = responsescorer
	}
}

// WithSamplesAggregator sets how multiple judge samples are reduced.
func WithSamplesAggregator(samplesAggregator samplesaggregator.SamplesAggregator) Option {
	return func(o *options) {
		o.samplesAggregator = samplesAggregator
	}
}

// WithInvocationsAggregator sets how per-invocation scores are aggregated.
func WithInvocationsAggregator(invocationsAggregator invocationsaggregator.InvocationsAggregator) Option {
	return func(o *options) {
		o.invocationsAggregator = invocationsAggregator
	}
}
