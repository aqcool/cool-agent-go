// Package errs provides helpers to convert between the agent ResponseError
package errs

import "github.com/aqcool/cool-agent-go/model"

// ToResponseError converts an error to a ResponseError.
var ToResponseError = func(err error) *model.ResponseError {
	respErr := model.ResponseErrorFromError(err, "")
	if respErr == nil {
		return nil
	}
	respErr.Message = err.Error()
	return respErr
}
