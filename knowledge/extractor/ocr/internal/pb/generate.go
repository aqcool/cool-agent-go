// Package internalpb contains the TurboOCR gRPC wire contract.
package internalpb

//go:generate protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative ocr.proto
//go:generate goimports -w ocr.pb.go ocr_grpc.pb.go
//go:generate gofmt -w -r "interface{} -> any" ocr_grpc.pb.go
