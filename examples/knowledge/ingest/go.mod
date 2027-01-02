module github.com/aqcool/cool-agent-go/examples/knowledge/ingest

go 1.26.0

require (
	github.com/aqcool/cool-agent-go v1.13.2-0.20261231191847-0b3d951bb797
	github.com/aqcool/cool-agent-go/knowledge/store/postgres v0.0.0-20261231191847-8c7d0ddff68a
	github.com/aqcool/cool-agent-go/knowledge/worker/asynq v0.0.0-20261231191847-d5fc47e280f9
	github.com/hibiken/asynq v0.26.0
	gorm.io/driver/postgres v1.5.11
	gorm.io/gorm v1.25.12
)

require (
	github.com/JohannesKaufmann/dom v0.2.0 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.4.0 // indirect
	github.com/aqcool/cool-doc-go v1.8.0 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/raitucarp/epub v0.5.1 // indirect
	github.com/richardlehane/mscfb v1.0.7 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/xuri/efp v0.0.1 // indirect
	github.com/xuri/excelize/v2 v2.11.0 // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	golang.org/x/image v0.44.0 // indirect
	golang.org/x/mod v0.38.0 // indirect
	golang.org/x/net v0.58.0 // indirect
	golang.org/x/tools v0.48.0 // indirect
)

require (
	github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc v0.0.0-20261231191848-fc708af066c9
	github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore v0.0.0-20261231191847-d5fc47e280f9 // indirect
	github.com/aqcool/cool-agent-go/knowledge/store/model v0.0.0-20261231191847-0b3d951bb797 // indirect
	github.com/bufbuild/protocompile v0.14.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20221227161230-091c0ba34f0a // indirect
	github.com/jackc/pgx/v5 v5.5.5 // indirect
	github.com/jackc/puddle/v2 v2.2.1 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/redis/go-redis/v9 v9.14.1 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/sony/sonyflake v1.3.0 // indirect
	github.com/spf13/cast v1.10.0 // indirect
	github.com/yuin/goldmark v1.7.13 // indirect
	go.uber.org/multierr v1.10.0 // indirect
	go.uber.org/zap v1.27.0 // indirect
	golang.org/x/crypto v0.55.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	golang.org/x/time v0.14.0 // indirect
	google.golang.org/protobuf v1.36.10 // indirect
	trpc.group/trpc-go/trpc-a2a-go v0.2.6-0.20260721084546-18c8244d0acb // indirect
)

replace github.com/aqcool/cool-agent-go => ../../..

replace github.com/aqcool/cool-agent-go/knowledge/store/postgres => ../../../knowledge/store/postgres

replace github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore => ../../../knowledge/store/internal/gormstore

replace github.com/aqcool/cool-agent-go/knowledge/store/model => ../../../knowledge/store/model

replace github.com/aqcool/cool-agent-go/knowledge/worker/asynq => ../../../knowledge/worker/asynq
