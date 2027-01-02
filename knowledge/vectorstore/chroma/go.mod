module github.com/aqcool/cool-agent-go/knowledge/vectorstore/chroma

go 1.21

require (
	github.com/aqcool/cool-agent-go v1.14.1
	github.com/aqcool/cool-agent-go/storage/chroma v1.14.1
)

replace (
	github.com/aqcool/cool-agent-go => ../../../
	github.com/aqcool/cool-agent-go/storage/chroma => ../../../storage/chroma
)
