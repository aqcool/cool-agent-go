module github.com/aqcool/cool-agent-go/knowledge/store/mysql

go 1.21.0

replace (
	github.com/aqcool/cool-agent-go => ../../../
	github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore => ../internal/gormstore
	github.com/aqcool/cool-agent-go/knowledge/store/model => ../model
)

require (
	github.com/aqcool/cool-agent-go v1.13.2-0.20261231191847-0b3d951bb797
	github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore v0.0.0-20261231191847-d5fc47e280f9
	github.com/go-sql-driver/mysql v1.9.3
	gorm.io/driver/mysql v1.5.7
	gorm.io/gorm v1.25.12
)

require (
	filippo.io/edwards25519 v1.1.0 // indirect
	github.com/aqcool/cool-agent-go/knowledge/store/model v0.0.0-20261231191847-0b3d951bb797 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/sony/sonyflake v1.3.0 // indirect
	golang.org/x/text v0.21.0 // indirect
)
