package responses_test

import (
	"github.com/aqcool/cool-agent-go/model/openai/sdkv3/responses"
	"github.com/aqcool/cool-agent-go/model/openai/sdkv3/responses/toolsearch"
)

func ExampleWithClientToolSearch_keyword() {
	search := toolsearch.NewKeyword(toolsearch.WithKeywordMaxResults(3))
	_ = responses.New("gpt-5.4", responses.WithClientToolSearch(search))
}
