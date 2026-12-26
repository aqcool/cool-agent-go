// Package qdrant provides a Qdrant-based implementation of the VectorStore interface.
// 提供基于 Qdrant 的向量存储实现。
package qdrant

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/qdrant/go-client/qdrant"

	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	qdrantstorage "github.com/aqcool/cool-agent-go/storage/qdrant"
)

var _ vectorstore.VectorStore = (*VectorStore)(nil)

// VectorStore implements vectorstore.VectorStore using Qdrant.
// 通过 Qdrant 实现向量存储接口。
type VectorStore struct {
	client          qdrantstorage.Client                   `desc:"服务客户端"`
	ownsClient      bool                                   `desc:"是否由当前实例负责关闭客户端"`
	opts            options                                `desc:"配置选项"`
	filterConverter searchfilter.Converter[*qdrant.Filter] `desc:"过滤条件转换器"`
	retryCfg        retryConfig                            `desc:"重试配置"`
	closeOnce       sync.Once                              `desc:"保证只关闭一次"`
}

// New creates a new Qdrant VectorStore.
// 创建 Qdrant 向量存储。
func New(ctx context.Context, opts ...Option) (*VectorStore, error) {
	o := defaultOptions
	for _, opt := range opts {
		opt(&o)
	}

	// Validate configuration
	// 校验配置。
	if o.dimension <= 0 {
		return nil, fmt.Errorf("%w: dimension must be positive, got %d", ErrInvalidConfig, o.dimension)
	}
	if o.collectionName == "" {
		return nil, fmt.Errorf("%w: collection name is required", ErrInvalidConfig)
	}

	client := o.client
	ownsClient := false
	if client == nil {
		var err error
		client, err = qdrantstorage.NewClient(ctx, o.clientBuilderOpts...)
		if err != nil {
			return nil, errors.Join(ErrConnectionFailed, err)
		}
		ownsClient = true
	}

	vs := &VectorStore{
		client:          client,
		ownsClient:      ownsClient,
		opts:            o,
		filterConverter: newFilterConverter(),
		retryCfg: retryConfig{
			maxRetries:     o.maxRetries,
			baseRetryDelay: o.baseRetryDelay,
			maxRetryDelay:  o.maxRetryDelay,
		},
	}

	if err := vs.ensureCollection(ctx); err != nil {
		if ownsClient {
			_ = client.Close()
		}
		return nil, err
	}

	return vs, nil
}

// Close closes the connection if it was created by the VectorStore.
// Safe to call multiple times; only the first call closes the client.
// 仅关闭向量存储自行创建的连接，可安全重复调用，只有首次会关闭客户端。
func (vs *VectorStore) Close() error {
	if vs.client == nil || !vs.ownsClient {
		return nil
	}
	var err error
	vs.closeOnce.Do(func() {
		err = vs.client.Close()
	})
	return err
}
