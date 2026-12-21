package httpfetch_test

import (
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/tool/webfetch/httpfetch"
	"github.com/stretchr/testify/require"
)

func TestWebFetch_1(t *testing.T) {
	wft := httpfetch.NewTool()

	// The Call method expects JSON input with a "urls" field
	args := `{"urls": ["https://geminicli.com/docs/tools/web-fetch/"]}`

	res, err := wft.Call(context.Background(), []byte(args))
	require.NoError(t, err)

	// Print the result for inspection
	t.Logf("Result: %+v", res)
}

func TestWebFetch_2(t *testing.T) {

	wft := httpfetch.NewTool()

	// The Call method expects JSON input with a "urls" field
	args := `{"urls": ["https://ai.google.dev/gemini-api/docs/url-context"]}`

	res, err := wft.Call(context.Background(), []byte(args))
	require.NoError(t, err)

	// Print the result for inspection
	t.Logf("Result: %+v", res)

}
