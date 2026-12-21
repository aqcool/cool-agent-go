// Package anthropic provides Anthropic-compatible model implementations.
package anthropic

import (
	"github.com/aqcool/cool-agent-go/model"
)

var (
	// WithHTTPClientName is the option for the HTTP client name.
	WithHTTPClientName = model.WithHTTPClientName
	// WithHTTPClientTransport is the option for the HTTP client transport.
	WithHTTPClientTransport = model.WithHTTPClientTransport
	// WithHTTPClientTimeout is the option for the HTTP client timeout.
	WithHTTPClientTimeout = model.WithHTTPClientTimeout
)

// HTTPClientOption is the option for the HTTP client.
type HTTPClientOption = model.HTTPClientOption

// HTTPClientOptions is the options for the HTTP client.
type HTTPClientOptions = model.HTTPClientOptions
