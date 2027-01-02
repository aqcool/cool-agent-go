module github.com/aqcool/cool-agent-go/examples/evaluation

go 1.26.0

replace (
	github.com/aqcool/cool-agent-go => ../../
	github.com/aqcool/cool-agent-go/evaluation => ../../evaluation
	github.com/aqcool/cool-agent-go/model/anthropic => ../../model/anthropic
	github.com/aqcool/cool-agent-go/model/gemini => ../../model/gemini
	github.com/aqcool/cool-agent-go/model/ollama => ../../model/ollama
	github.com/aqcool/cool-agent-go/model/provider => ../../model/provider
	github.com/aqcool/cool-agent-go/runner/bestofn => ../../runner/bestofn
	github.com/aqcool/cool-agent-go/server/evaluation => ../../server/evaluation
	github.com/aqcool/cool-agent-go/server/promptiter => ../../server/promptiter
	github.com/aqcool/cool-agent-go/storage/mysql => ../../storage/mysql
)

require (
	github.com/aqcool/cool-agent-go v1.13.2-0.20261231191847-0b3d951bb797
	github.com/aqcool/cool-agent-go/evaluation v1.13.1
	github.com/aqcool/cool-agent-go/runner/bestofn v1.13.1
	github.com/aqcool/cool-agent-go/server/evaluation v1.13.1
	github.com/aqcool/cool-agent-go/server/promptiter v1.13.1
	github.com/stretchr/testify v1.11.1
	github.com/yanyiwu/gojieba v1.4.7
	trpc.group/trpc-go/trpc-mcp-go v0.0.10
)

require (
	cloud.google.com/go v0.123.0 // indirect
	cloud.google.com/go/auth v0.17.0 // indirect
	cloud.google.com/go/compute/metadata v0.9.0 // indirect
	filippo.io/edwards25519 v1.1.1 // indirect
	github.com/JohannesKaufmann/dom v0.2.0 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.4.0 // indirect
	github.com/anthropics/anthropic-sdk-go v1.37.0 // indirect
	github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore v0.0.0-20261231191847-d5fc47e280f9 // indirect
	github.com/aqcool/cool-agent-go/knowledge/store/model v0.0.0-20261231191847-0b3d951bb797 // indirect
	github.com/aqcool/cool-agent-go/knowledge/store/postgres v0.0.0-20261231191847-8c7d0ddff68a // indirect
	github.com/aqcool/cool-agent-go/knowledge/worker/asynq v0.0.0-20261231191847-d5fc47e280f9 // indirect
	github.com/aqcool/cool-agent-go/model/anthropic v1.13.1 // indirect
	github.com/aqcool/cool-agent-go/model/gemini v1.13.1 // indirect
	github.com/aqcool/cool-agent-go/model/ollama v1.13.1 // indirect
	github.com/aqcool/cool-agent-go/model/provider v1.13.1 // indirect
	github.com/aqcool/cool-agent-go/storage/mysql v1.13.1 // indirect
	github.com/aqcool/cool-doc-go v1.8.0 // indirect
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/bmatcuk/doublestar/v4 v4.9.1 // indirect
	github.com/bufbuild/protocompile v0.14.1 // indirect
	github.com/buger/jsonparser v1.1.2 // indirect
	github.com/cenkalti/backoff/v4 v4.3.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/creack/pty v1.1.24 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
	github.com/felixge/httpsnoop v1.0.4 // indirect
	github.com/getkin/kin-openapi v0.131.0 // indirect
	github.com/go-logr/logr v1.4.3 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-openapi/jsonpointer v0.21.0 // indirect
	github.com/go-openapi/swag v0.23.0 // indirect
	github.com/go-sql-driver/mysql v1.9.3 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/google/s2a-go v0.1.9 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/googleapis/enterprise-certificate-proxy v0.3.7 // indirect
	github.com/googleapis/gax-go/v2 v2.15.0 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.22.0 // indirect
	github.com/hashicorp/errwrap v1.1.0 // indirect
	github.com/hashicorp/go-multierror v1.1.1 // indirect
	github.com/hibiken/asynq v0.26.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20221227161230-091c0ba34f0a // indirect
	github.com/jackc/pgx/v5 v5.5.5 // indirect
	github.com/jackc/puddle/v2 v2.2.1 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/josharian/intern v1.0.0 // indirect
	github.com/mailru/easyjson v0.9.0 // indirect
	github.com/mohae/deepcopy v0.0.0-20170929034955-c48cc78d4826 // indirect
	github.com/neurosnap/sentences v1.1.2 // indirect
	github.com/oasdiff/yaml v0.0.0-20250309154309-f31be36b4037 // indirect
	github.com/oasdiff/yaml3 v0.0.0-20250309153720-d2182401db90 // indirect
	github.com/ollama/ollama v0.17.1 // indirect
	github.com/openai/openai-go v1.12.0 // indirect
	github.com/panjf2000/ants/v2 v2.10.0 // indirect
	github.com/perimeterx/marshmallow v1.1.5 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/qmuntal/gltf v0.29.0 // indirect
	github.com/raitucarp/epub v0.5.1 // indirect
	github.com/redis/go-redis/v9 v9.14.1 // indirect
	github.com/richardlehane/mscfb v1.0.7 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.2 // indirect
	github.com/sony/sonyflake v1.3.0 // indirect
	github.com/spf13/cast v1.10.0 // indirect
	github.com/tidwall/gjson v1.18.0 // indirect
	github.com/tidwall/match v1.1.1 // indirect
	github.com/tidwall/pretty v1.2.1 // indirect
	github.com/tidwall/sjson v1.2.5 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/wk8/go-ordered-map/v2 v2.1.8 // indirect
	github.com/xuri/efp v0.0.1 // indirect
	github.com/xuri/excelize/v2 v2.11.0 // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yuin/goldmark v1.7.13 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.63.0 // indirect
	go.opentelemetry.io/otel v1.41.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.29.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.29.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp v1.29.0 // indirect
	go.opentelemetry.io/otel/metric v1.41.0 // indirect
	go.opentelemetry.io/otel/sdk v1.41.0 // indirect
	go.opentelemetry.io/otel/trace v1.41.0 // indirect
	go.opentelemetry.io/proto/otlp v1.3.1 // indirect
	go.uber.org/multierr v1.10.0 // indirect
	go.uber.org/zap v1.27.0 // indirect
	golang.org/x/crypto v0.55.0 // indirect
	golang.org/x/image v0.44.0 // indirect
	golang.org/x/mod v0.38.0 // indirect
	golang.org/x/net v0.58.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	golang.org/x/time v0.14.0 // indirect
	golang.org/x/tools v0.48.0 // indirect
	google.golang.org/genai v1.36.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20251202230838-ff82c1b0f217 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20251202230838-ff82c1b0f217 // indirect
	google.golang.org/grpc v1.79.3 // indirect
	google.golang.org/protobuf v1.36.10 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	gorm.io/driver/postgres v1.5.11 // indirect
	gorm.io/gorm v1.25.12 // indirect
	trpc.group/trpc-go/trpc-a2a-go v0.2.6-0.20260721084546-18c8244d0acb // indirect
)

require (
	github.com/aqcool/cool-agent-go/examples/knowledge/ingest v0.0.0-20261231191847-5f5a8e49694c
	github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc v0.0.0-20261231191848-fc708af066c9 // indirect
)

replace github.com/aqcool/cool-agent-go/knowledge/store/postgres => ../../knowledge/store/postgres

replace github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore => ../../knowledge/store/internal/gormstore

replace github.com/aqcool/cool-agent-go/knowledge/store/model => ../../knowledge/store/model

replace github.com/aqcool/cool-agent-go/knowledge/worker/asynq => ../../knowledge/worker/asynq

replace github.com/aqcool/cool-agent-go/examples/knowledge/ingest => ../../examples/knowledge/ingest
