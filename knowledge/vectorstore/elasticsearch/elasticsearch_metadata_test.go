package elasticsearch

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
)

// TestVectorStore_Close tests Close method
// 测试关闭方法。
func TestVectorStore_Close(t *testing.T) {
	tests := []struct {
		name    string `desc:"测试用例名称"`
		wantErr bool   `desc:"是否预期出错"`
	}{
		{
			name:    "close_success",
			wantErr: false,
		},
		{
			name:    "close_multiple_times",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := newMockClient()
			mc.indexExists = true
			vs := newTestVectorStore(t, mc)

			err := vs.Close()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}

			// Close again to test idempotency
			// 再次关闭以测试幂等性。
			if tt.name == "close_multiple_times" {
				err = vs.Close()
				require.NoError(t, err)
			}
		})
	}
}

// TestVectorStore_GetMetadata tests GetMetadata method
// 测试元数据获取方法。
func TestVectorStore_GetMetadata(t *testing.T) {
	tests := []struct {
		name      string                                                    `desc:"测试用例名称"`
		setupDocs func(*mockClient)                                         `desc:"准备测试文档的函数"`
		wantErr   bool                                                      `desc:"是否预期出错"`
		errMsg    string                                                    `desc:"错误消息"`
		validate  func(*testing.T, map[string]vectorstore.DocumentMetadata) `desc:"校验函数"`
	}{
		{
			name: "get_all_metadata",
			setupDocs: func(mc *mockClient) {
				// Setup search hits for GetMetadata
				// 准备读取元数据所需的命中结果。
				mc.SetSearchHits([]map[string]any{
					{
						"_source": map[string]any{
							"id":      "doc1",
							"name":    "Doc 1",
							"content": "Content 1",
						},
					},
					{
						"_source": map[string]any{
							"id":      "doc2",
							"name":    "Doc 2",
							"content": "Content 2",
						},
					},
				})
			},
			wantErr: false,
			validate: func(t *testing.T, metadata map[string]vectorstore.DocumentMetadata) {
				assert.NotNil(t, metadata)
			},
		},
		{
			name: "client_error",
			setupDocs: func(mc *mockClient) {
				mc.SetSearchError(errors.New("search failed"))
			},
			wantErr: true,
			errMsg:  "search failed",
		},
		{
			name: "doc_builder_error_is_tolerated",
			setupDocs: func(mc *mockClient) {
				mc.SetSearchHits([]map[string]any{
					{
						"_source": map[string]any{
							"id":      "doc1",
							"name":    "Doc 1",
							"content": "Content 1",
						},
					},
				})
			},
			wantErr: false,
			validate: func(
				t *testing.T,
				metadata map[string]vectorstore.DocumentMetadata,
			) {
				assert.NotNil(t, metadata)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := newMockClient()
			mc.indexExists = true
			tt.setupDocs(mc)
			builder := func(json.RawMessage) (*document.Document, []float64, error) {
				return nil, nil, errors.New("doc builder failed")
			}
			opts := []Option{}
			if tt.name == "doc_builder_error_is_tolerated" {
				opts = append(opts, WithDocBuilder(builder))
			}
			vs := newTestVectorStore(t, mc, opts...)

			metadata, err := vs.GetMetadata(context.Background())

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMsg != "" {
					assert.Contains(t, err.Error(), tt.errMsg)
				}
			} else {
				require.NoError(t, err)
				if tt.validate != nil {
					tt.validate(t, metadata)
				}
			}
		})
	}
}
