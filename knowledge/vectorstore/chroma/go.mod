module github.com/aqcool/cool-agent-go/knowledge/vectorstore/chroma

go 1.21

require (
	github.com/aqcool/cool-agent-go v1.13.1-0.20261220191301-1a2ab1a8c165
	github.com/aqcool/cool-agent-go/storage/chroma v1.13.1-0.20261220191301-1a2ab1a8c165
)

replace (
	github.com/aqcool/cool-agent-go => ../../../
	github.com/aqcool/cool-agent-go/storage/chroma => ../../../storage/chroma
)
