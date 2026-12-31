module github.com/aqcool/cool-agent-go/knowledge/store/paradedb

go 1.21

replace (
	github.com/aqcool/cool-agent-go => ../../../
	github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore => ../internal/gormstore
	github.com/aqcool/cool-agent-go/knowledge/store/model => ../model
)

require (
	github.com/aqcool/cool-agent-go v1.13.2-0.20261231191847-0b3d951bb797
	github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore v0.0.0-20261231191847-d5fc47e280f9
	gorm.io/driver/postgres v1.5.11
	gorm.io/gorm v1.25.12
)

require (
	github.com/aqcool/cool-agent-go/knowledge/store/model v0.0.0-20261231191847-0b3d951bb797 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20221227161230-091c0ba34f0a // indirect
	github.com/jackc/pgx/v5 v5.5.5 // indirect
	github.com/jackc/puddle/v2 v2.2.1 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/sony/sonyflake v1.3.0 // indirect
	golang.org/x/crypto v0.32.0 // indirect
	golang.org/x/sync v0.10.0 // indirect
	golang.org/x/text v0.21.0 // indirect
)
