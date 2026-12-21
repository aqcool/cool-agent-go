package responsejson

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/model"
)

func TestUnmarshalContent(t *testing.T) {
	var payload struct {
		Score float64 `json:"score"`
	}

	err := UnmarshalContent(makeResponse("```json\n{\"score\":0.5}\n```"), &payload)
	require.NoError(t, err)
	assert.Equal(t, 0.5, payload.Score)
}

func TestUnmarshalContentRejectsInvalidResponse(t *testing.T) {
	var payload struct {
		Score float64 `json:"score"`
	}

	err := UnmarshalContent(nil, &payload)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "response is nil")

	err = UnmarshalContent(&model.Response{}, &payload)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no choices in response")

	err = UnmarshalContent(makeResponse(""), &payload)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty response text")
}

func TestUnmarshalContentRejectsInvalidJSON(t *testing.T) {
	var payload struct {
		Score float64 `json:"score"`
	}

	err := UnmarshalContent(makeResponse("definitely not json"), &payload)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unmarshal response json")
}

func makeResponse(content string) *model.Response {
	return &model.Response{
		Choices: []model.Choice{{Message: model.Message{Content: content}}},
	}
}
