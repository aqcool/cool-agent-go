package model

import (
	"context"
	"runtime/debug"

	"github.com/aqcool/cool-agent-go/log"
)

// RecoverCallbackPanic converts provider callback panics into logged errors so
// user-defined hooks cannot crash the framework's streaming goroutines.
func RecoverCallbackPanic(ctx context.Context, stage string) {
	if recovered := recover(); recovered != nil {
		log.ErrorfContext(
			ctx,
			log.PanicPrefix+" %s panic: %v\n%s",
			stage,
			recovered,
			string(debug.Stack()),
		)
	}
}
