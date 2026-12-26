package age

import (
	"fmt"

	"github.com/aqcool/cool-agent-go/storage/postgres"
)

const (
	defaultGraphName = "knowledge_graph"
)

type options struct {
	dsn          string `desc:"数据库连接字符串"`
	instanceName string `desc:"实例名称"`

	graphName string `desc:"图名称"`
}

var defaultOptions = options{
	graphName: defaultGraphName,
}

// Option configures an AGE graph store.
// 配置 AGE 图存储的选项。
type Option func(*options)

// WithGraphName sets the Apache AGE graph name.
// 设置 Apache AGE 的图名称。
func WithGraphName(name string) Option {
	return func(o *options) {
		o.graphName = name
	}
}

// WithClientDSN sets the PostgreSQL DSN used for the AGE backend.
// 设置 AGE 后端使用的 PostgreSQL 连接字符串。
func WithClientDSN(dsn string) Option {
	return func(o *options) {
		o.dsn = dsn
	}
}

// WithPostgresInstance uses a registered postgres instance from storage/postgres.
// 使用已在存储包中注册的 PostgreSQL 实例。
func WithPostgresInstance(instanceName string) Option {
	return func(o *options) {
		o.instanceName = instanceName
	}
}

func (o options) builderOptions() ([]postgres.ClientBuilderOpt, error) {
	if o.instanceName != "" {
		builderOpts, ok := postgres.GetPostgresInstance(o.instanceName)
		if !ok {
			return nil, fmt.Errorf("postgres instance %s not found", o.instanceName)
		}
		return builderOpts, nil
	}
	if o.dsn != "" {
		return []postgres.ClientBuilderOpt{postgres.WithClientConnString(o.dsn)}, nil
	}
	return nil, fmt.Errorf("age: graph store requires WithClientDSN or WithPostgresInstance")
}
