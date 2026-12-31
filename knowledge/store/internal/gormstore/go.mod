module github.com/aqcool/cool-agent-go/knowledge/store/internal/gormstore

go 1.21

replace (
	github.com/aqcool/cool-agent-go => ../../../../
	github.com/aqcool/cool-agent-go/knowledge/store/model => ../../model
)

require (
	github.com/aqcool/cool-agent-go v1.13.2-0.20261231191847-0b3d951bb797
	github.com/aqcool/cool-agent-go/knowledge/store/model v0.0.0-20261231191847-0b3d951bb797
	github.com/sony/sonyflake v1.3.0
	gorm.io/gorm v1.25.12
)

require (
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	golang.org/x/text v0.21.0 // indirect
)
