module github.com/aqcool/cool-agent-go/knowledge/vectorstore/sqlitevec

go 1.24.0

toolchain go1.24.11

replace github.com/aqcool/cool-agent-go => ../../..

require (
	github.com/aqcool/cool-agent-go v1.13.1-0.20261220191301-1a2ab1a8c165
	github.com/asg017/sqlite-vec-go-bindings v0.1.6
	github.com/mattn/go-sqlite3 v1.14.32
	github.com/stretchr/testify v1.11.1
)

require (
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/ncruces/go-sqlite3 v0.17.1 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/tetratelabs/wazero v1.7.3 // indirect
	golang.org/x/sys v0.30.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)
