module github.com/aqcool/cool-agent-go/knowledge/vectorstore/chroma

go 1.21

require (
	github.com/aqcool/cool-agent-go v1.13.0
	github.com/aqcool/cool-agent-go/storage/chroma v0.0.0-20260918030357-77622b3d26d9
)

replace (
	github.com/aqcool/cool-agent-go => ../../../
	github.com/aqcool/cool-agent-go/storage/chroma => ../../../storage/chroma
)
