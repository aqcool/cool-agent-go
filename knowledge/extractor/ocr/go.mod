module github.com/aqcool/cool-agent-go/knowledge/extractor/ocr

go 1.21

replace github.com/aqcool/cool-agent-go => ../../..

require (
	github.com/PaddlePaddle/PaddleOCR/api_sdk/go v0.2.0
	github.com/aqcool/cool-agent-go v1.13.2-0.20270101135556-902b15bea18b
	golang.org/x/image v0.21.0
	google.golang.org/grpc v1.65.0
	google.golang.org/protobuf v1.34.2
)

require (
	golang.org/x/net v0.34.0 // indirect
	golang.org/x/sys v0.30.0 // indirect
	golang.org/x/text v0.21.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20240822170219-fc7c04adadcd // indirect
)
