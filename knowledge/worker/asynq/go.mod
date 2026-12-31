module github.com/aqcool/cool-agent-go/knowledge/worker/asynq

go 1.24.0

replace github.com/aqcool/cool-agent-go => ../../..

require (
	github.com/alicebob/miniredis/v2 v2.35.0
	github.com/aqcool/cool-agent-go v1.13.2-0.20261231191847-0b3d951bb797
	github.com/hibiken/asynq v0.26.0
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/redis/go-redis/v9 v9.14.1 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/spf13/cast v1.10.0 // indirect
	github.com/yuin/gopher-lua v1.1.1 // indirect
	golang.org/x/sys v0.37.0 // indirect
	golang.org/x/time v0.14.0 // indirect
	google.golang.org/protobuf v1.36.10 // indirect
)
