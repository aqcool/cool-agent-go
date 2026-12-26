// Package httpclient provides a common HTTP client for Reranker implementations.
// 提供重排器共用的 HTTP 客户端。
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/reranker"
	"github.com/aqcool/cool-agent-go/log"
)

// Client is a shared HTTP client for Cross-Encoder based rerankers.
// It handles the common logic of sending requests to APIs compatible with Cohere/Infinity.
// 交叉编码器重排器共用的客户端，负责向兼容 Cohere 或 Infinity 的 API 发送请求。
type Client struct {
	client *http.Client `desc:"服务客户端"`
}

// NewClient creates a new Client.
// 创建客户端。
func NewClient(client *http.Client) *Client {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{client: client}
}

// RerankRequest represents the request payload for reranking.
// 表示重排请求数据。
type RerankRequest struct {
	Model     string   `json:"model,omitempty" desc:"模型名称"`
	Query     string   `json:"query" desc:"查询内容"`
	Documents []string `json:"documents" desc:"文档列表"`
	TopN      int      `json:"top_n,omitempty" desc:"返回结果数上限"`
}

type rerankResponse struct {
	Results []rerankResult `json:"results" desc:"结果列表"`
}

type rerankResult struct {
	Index          int     `json:"index" desc:"结果索引"`
	RelevanceScore float64 `json:"relevance_score" desc:"相关度得分"`
}

// Rerank performs the reranking request.
// 发送重排请求。
func (c *Client) Rerank(
	ctx context.Context,
	endpoint string,
	apiKey string,
	reqPayload RerankRequest,
	originalResults []*reranker.Result,
) ([]*reranker.Result, error) {
	if endpoint == "" {
		return nil, fmt.Errorf("endpoint is empty")
	}

	reqBody, err := json.Marshal(reqPayload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewBuffer(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var apiResp rerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	// Map scores back to results
	// 将分数映射回对应结果。
	rerankedResults := make([]*reranker.Result, 0, len(apiResp.Results))
	for _, r := range apiResp.Results {
		if r.Index >= 0 && r.Index < len(originalResults) {
			originalRes := originalResults[r.Index]
			newRes := *originalRes
			newRes.Score = r.RelevanceScore
			rerankedResults = append(rerankedResults, &newRes)
		} else {
			log.Warnf("Invalid index from reranker: %d", r.Index)
		}
	}

	// Sort by score descending
	// 按分数降序排列。
	sort.Slice(rerankedResults, func(i, j int) bool {
		return rerankedResults[i].Score > rerankedResults[j].Score
	})

	return rerankedResults, nil
}
