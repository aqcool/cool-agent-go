// Package tool provides knowledge search tools for agents.
// 为智能体提供知识搜索工具。
package tool

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aqcool/cool-agent-go/agent"
	"github.com/aqcool/cool-agent-go/event"
	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/tool"
	"github.com/aqcool/cool-agent-go/tool/function"
)

const (
	defaultMaxResults        = 10
	defaultMinScore          = 0.0
	defaultSearchHistorySize = 10
	agenticFilterPromptIntro = "You are a helpful assistant that can search for relevant information in the knowledge base."

	// metadataFilterHint is appended to the tool description when no explicit
	// agenticFilterInfo is provided. It teaches the LLM that metadata fields
	// from search results can be used to construct filter conditions.
	// 未显式提供智能过滤信息时，在描述末尾提示模型可用搜索结果中的元数据构造过滤条件。
	metadataFilterHint = `Each search result contains two types of filterable fields:

  1. Document text — shown as "text" in results, but use field name
     "content" when constructing filters. Use the "like" operator for
     substring matching against the original document content.

  2. "metadata.*" — structured metadata fields. Keys in results appear
     without prefix (e.g. "source", "topic"), but when constructing
     filters, prefix them with "metadata." (e.g. "metadata.source").

You can use these field names and values from previous search results
to construct filter conditions for more precise subsequent searches.

Example — given a search result like:
  {
    "text": "Graph state is the core mechanism...",
    "metadata": {"source": "docs/graph.md", "topic": "architecture"},
    "score": 0.87
  }

  Filter by document text (use "content" as field name, not "text";
  use %% wildcards for substring matching):
    {"field": "content", "operator": "like", "value": "%graph state%"}

  Filter by metadata (note the "metadata." prefix):
    {"field": "metadata.topic", "operator": "eq", "value": "architecture"}

  Filter by metadata (multiple values):
    {"field": "metadata.topic", "operator": "in", "value": ["architecture", "api"]}

  Combine content and metadata:
    {"operator": "and", "value": [
      {"field": "content", "operator": "like", "value": "%graph state%"},
      {"field": "metadata.source", "operator": "eq", "value": "docs/graph.md"}
    ]}

Available operators:
  eq, ne, gt, gte, lt, lte, in, not in, like, not like, between, and, or

Usage modes:
  - query + filter: use together for semantic search narrowed by metadata constraints.
  - filter only: omit query and use filter alone for pure metadata-based retrieval.
  - query only: omit filter for standard semantic search.
  At least one of query or filter must be provided.

Note:
  For logical operators (and/or), use "value" to specify an array of sub-conditions.`
)

// KnowledgeSearchRequest represents the input for the knowledge search tool.
// 表示知识搜索工具的输入。
type KnowledgeSearchRequest struct {
	Query string `json:"query" jsonschema:"description=The search query to find relevant information in the knowledge base" desc:"查询内容"`
}

// KnowledgeSearchResponse represents the response from the knowledge search tool.
// 表示知识搜索工具的响应。
type KnowledgeSearchResponse struct {
	Documents []*DocumentResult `json:"documents" desc:"文档列表"`
	Message   string            `json:"message,omitempty" desc:"结果说明"`
}

// DocumentResult represents a single document result with metadata and score.
// 表示带元数据和分数的单篇文档结果。
type DocumentResult struct {
	ID       string         `json:"id,omitempty" desc:"唯一标识"`
	Text     string         `json:"text" desc:"命中文档的正文"`
	Metadata map[string]any `json:"metadata,omitempty" desc:"附加元数据"`
	Score    float64        `json:"score" desc:"检索得分"`
}

// Option is a function that configures the knowledge search tool.
// 配置知识搜索工具的函数。
type Option func(*options)

// ResultPostProcessor post-processes the search response before it is returned
// to the LLM. It receives the current invocation context and the raw response,
// and may mutate the response (e.g. filter out duplicate documents) or rewrite
// the Message field. Implementations must be safe for concurrent use.
// 在返回给模型前接收调用上下文和原始响应，可修改响应、过滤重复文档或重写消息；实现必须支持并发调用。
type ResultPostProcessor func(ctx context.Context, resp *KnowledgeSearchResponse) *KnowledgeSearchResponse

type autoMemoryPollutingTool struct {
	tool.CallableTool `desc:"可调用工具"`
}

func (t *autoMemoryPollutingTool) PollutesAutoMemory() bool {
	return true
}

type options struct {
	toolName            string                                 `desc:"工具名称"`
	toolDescription     string                                 `desc:"工具说明"`
	staticFilter        map[string]any                         `desc:"固定过滤条件"`
	conditionedFilter   *searchfilter.UniversalFilterCondition `desc:"按条件生成的过滤器"`
	maxResults          int                                    `desc:"最多返回的结果数"`
	minScore            float64                                `desc:"最低相关度得分"`
	excludeMetadataKeys map[string]struct{}                    `desc:"排除的元数据键"`
	postProcessor       ResultPostProcessor                    `desc:"结果后处理函数"`
	includeContent      bool                                   `desc:"是否包含正文"`
}

// WithToolName sets the name of the knowledge search tool.
// 设置知识搜索工具名称。
func WithToolName(toolName string) Option {
	return func(opts *options) {
		opts.toolName = toolName
	}
}

// WithToolDescription sets the description of the knowledge search tool.
// 设置知识搜索工具描述。
func WithToolDescription(toolDescription string) Option {
	return func(opts *options) {
		opts.toolDescription = toolDescription
	}
}

// WithFilter sets a static metadata filter (simple AND logic).
// Multiple key-value pairs are combined with AND.
// For OR/nested conditions, use WithConditionedFilter.
// 设置静态元数据过滤器，多个键值对按逻辑与组合；逻辑或及嵌套条件请用复合过滤器。
func WithFilter(filter map[string]any) Option {
	return func(opts *options) {
		opts.staticFilter = filter
	}
}

// WithConditionedFilter sets a static complex filter with OR/AND/nested logic.
// Supports operators: eq, ne, gt, gte, lt, lte, in, not in, like, not like, between, and, or.
// For simple AND-only filters, use WithFilter instead.
// 设置支持与、或及嵌套逻辑的静态复合条件，可进行比较、集合、模式及区间匹配；简单与条件用 WithFilter。
func WithConditionedFilter(filterCondition *searchfilter.UniversalFilterCondition) Option {
	return func(opts *options) {
		opts.conditionedFilter = filterCondition
	}
}

// WithMaxResults sets the maximum number of documents to return.
// Default is 10 if not specified.
// 设置最多返回的文档数，默认 10。
func WithMaxResults(maxResults int) Option {
	return func(opts *options) {
		opts.maxResults = maxResults
	}
}

// WithMinScore sets the minimum relevance score threshold (0.0 to 1.0).
// Documents with scores below this threshold will be filtered out.
// Default is 0.0 if not specified.
// 设置最低相关性分数（0 到 1），低于阈值的文档会被过滤，默认 0。
func WithMinScore(minScore float64) Option {
	return func(opts *options) {
		opts.minScore = minScore
	}
}

// WithExcludeMetadataKeys excludes the specified metadata keys from each
// returned document before the result is handed to the LLM. This is useful
// when certain metadata fields are verbose or low-value for the model
// (e.g. import lists, raw language tag, chunk index).
//
// Semantics: this option is additive. Multiple calls to WithExcludeMetadataKeys
// accumulate into a single exclusion set on the underlying options, rather
// than replacing the previously-configured keys. Empty or duplicate keys are
// ignored. This makes it safe for higher-level helpers (for example, the code
// search tool constructor) to pass a default exclusion list and still let
// callers extend it.
// 返回给模型前移除指定元数据键，适合排除冗长或低价值信息；多次调用累加，忽略空键和重复键，调用方可扩展默认列表。
func WithExcludeMetadataKeys(keys ...string) Option {
	return func(opts *options) {
		if len(keys) == 0 {
			return
		}
		if opts.excludeMetadataKeys == nil {
			opts.excludeMetadataKeys = make(map[string]struct{}, len(keys))
		}
		for _, k := range keys {
			if k == "" {
				continue
			}
			opts.excludeMetadataKeys[k] = struct{}{}
		}
	}
}

// WithResultPostProcessor registers a post-processor that is invoked right
// before the knowledge search response is returned to the LLM. Typical use
// cases include cross-call deduplication and result rewriting. Passing nil is
// a no-op.
// 注册返回响应给模型前执行的后处理器，可跨调用去重或改写结果；传入 nil 不生效。
func WithResultPostProcessor(p ResultPostProcessor) Option {
	return func(opts *options) {
		if p == nil {
			return
		}
		opts.postProcessor = p
	}
}

func withIncludeContentDefault(include bool) Option {
	return func(opts *options) {
		opts.includeContent = include
	}
}

// NewKnowledgeSearchTool creates a function tool for knowledge search using
// the Knowledge interface.
// This tool allows agents to search for relevant information in the knowledge base.
// 基于知识库接口创建函数工具，供智能体搜索相关信息。
func NewKnowledgeSearchTool(kb knowledge.Knowledge, opts ...Option) tool.Tool {
	opt := &options{
		maxResults:     defaultMaxResults,
		minScore:       defaultMinScore,
		includeContent: true,
	}
	for _, o := range opts {
		o(opt)
	}
	searchFunc := func(ctx context.Context, req *KnowledgeSearchRequest) (*KnowledgeSearchResponse, error) {
		if req.Query == "" {
			return nil, errors.New("query cannot be empty")
		}
		invocation, ok := agent.InvocationFromContext(ctx)
		var runnerFilter map[string]any
		var runnerConditionedFilter *searchfilter.UniversalFilterCondition
		if !ok || invocation == nil {
			log.DebugfContext(ctx, "knowledge search tool: no invocation found in context")
		} else {
			runnerFilter = invocation.RunOptions.KnowledgeFilter
			runnerConditionedFilter = invocation.RunOptions.KnowledgeConditionedFilter
		}

		agentFilterCondition := convertMetadataToFilterCondition(opt.staticFilter)
		runnerFilterCondition := convertMetadataToFilterCondition(runnerFilter)
		finalFilter := mergeFilterConditions(agentFilterCondition, opt.conditionedFilter, runnerFilterCondition, runnerConditionedFilter)
		history, userID, sessionID := searchContextFromInvocation(invocation)

		searchReq := &knowledge.SearchRequest{
			Query:     req.Query,
			History:   history,
			UserID:    userID,
			SessionID: sessionID,
			SearchFilter: &knowledge.SearchFilter{
				FilterCondition: finalFilter,
			},
			MaxResults: opt.maxResults,
			MinScore:   opt.minScore,
		}

		result, err := kb.Search(ctx, searchReq)
		if err != nil {
			return nil, fmt.Errorf("search failed: %w", err)
		}

		resp, err := convertSearchResults(result, opt.excludeMetadataKeys, opt.includeContent)
		if err != nil {
			return nil, err
		}
		return applyPostProcessor(ctx, resp, opt.postProcessor), nil
	}

	toolName := opt.toolName
	if toolName == "" {
		toolName = "knowledge_search"
	}
	description := opt.toolDescription
	if description == "" {
		description = "Search for relevant information in the knowledge base. " +
			"Use this tool to find context and facts to help answer user questions."
	}
	return &autoMemoryPollutingTool{
		CallableTool: function.NewFunctionTool(
			searchFunc,
			function.WithName(toolName),
			function.WithDescription(description),
		),
	}
}

// KnowledgeSearchRequestWithFilter represents the input with filter for the knowledge search tool.
// 表示带过滤条件的知识搜索输入。
type KnowledgeSearchRequestWithFilter struct {
	Query          string                                 `json:"query,omitempty" jsonschema:"description=The search query to find relevant information in the knowledge base. Can be empty when using only filters." desc:"查询内容"`
	Filter         *searchfilter.UniversalFilterCondition `json:"filter,omitempty" jsonschema:"description=Filter conditions to apply to the search query. Use lowercase operators eq ne gt gte lt lte in not in like not like between and or." desc:"过滤条件"`
	IncludeContent *bool                                  `json:"include_content,omitempty" jsonschema:"description=Whether to include full document content in the response. Default depends on the tool; graph tools default to false to keep responses compact." desc:"是否包含节点正文"`
}

// NewAgenticFilterSearchTool creates a knowledge search tool with dynamic agent-controlled filtering.
// The agent can analyze user queries and construct filters dynamically.
//
// Parameters:
//   - kb: The knowledge base to search
//   - agenticFilterInfo: Available metadata fields and values, e.g., {"category": ["doc", "tutorial"]}
//   - opts: Optional static filters (WithFilter/WithConditionedFilter) always applied
//
// 创建可由智能体根据用户查询动态构造过滤条件的工具；指定目标知识库、可用元数据字段和值，另可配置始终生效的静态过滤器。
func NewAgenticFilterSearchTool(
	kb knowledge.Knowledge,
	agenticFilterInfo map[string][]any,
	opts ...Option,
) tool.Tool {
	opt := &options{
		maxResults:     defaultMaxResults,
		minScore:       defaultMinScore,
		includeContent: true,
	}
	for _, o := range opts {
		o(opt)
	}
	searchFunc := func(ctx context.Context, req *KnowledgeSearchRequestWithFilter) (*KnowledgeSearchResponse, error) {
		// Query can be empty when using only filters for metadata-based retrieval
		// 仅按元数据过滤时查询文本可为空。
		if req.Query == "" && req.Filter == nil {
			return nil, errors.New("at least one of query or filter must be provided")
		}

		invocation, ok := agent.InvocationFromContext(ctx)
		var runnerFilter map[string]any
		var runnerConditionedFilter *searchfilter.UniversalFilterCondition
		if !ok || invocation == nil {
			log.DebugfContext(ctx, "knowledge search tool: no invocation found in context")
		} else {
			runnerFilter = invocation.RunOptions.KnowledgeFilter
			runnerConditionedFilter = invocation.RunOptions.KnowledgeConditionedFilter
		}

		agentMetadataCondition := convertMetadataToFilterCondition(opt.staticFilter)
		runnerFilterCondition := convertMetadataToFilterCondition(runnerFilter)
		finalFilter := mergeFilterConditions(agentMetadataCondition, opt.conditionedFilter, runnerFilterCondition, runnerConditionedFilter, req.Filter)
		history, userID, sessionID := searchContextFromInvocation(invocation)

		searchReq := &knowledge.SearchRequest{
			Query:     req.Query,
			History:   history,
			UserID:    userID,
			SessionID: sessionID,
			SearchFilter: &knowledge.SearchFilter{
				FilterCondition: finalFilter,
			},
			MaxResults: opt.maxResults,
			MinScore:   opt.minScore,
		}

		// Set search mode based on whether query is provided
		// When query is empty, use filter-only search mode
		// 根据是否提供查询文本选择搜索模式，空查询只做过滤。
		if req.Query == "" {
			searchReq.SearchMode = vectorstore.SearchModeFilter
		}

		result, err := kb.Search(ctx, searchReq)
		if err != nil {
			return nil, fmt.Errorf("search failed: %w", err)
		}

		includeContent := opt.includeContent
		if req.IncludeContent != nil {
			includeContent = *req.IncludeContent
		}
		resp, err := convertSearchResults(result, opt.excludeMetadataKeys, includeContent)
		if err != nil {
			return nil, err
		}
		return applyPostProcessor(ctx, resp, opt.postProcessor), nil
	}

	toolName := opt.toolName
	if toolName == "" {
		toolName = "knowledge_search_with_agentic_filter"
	}
	filterInfo := generateAgenticFilterPrompt(agenticFilterInfo)
	description := composeAgenticToolDescription(opt.toolDescription, filterInfo)
	return &autoMemoryPollutingTool{
		CallableTool: function.NewFunctionTool(
			searchFunc,
			function.WithName(toolName),
			function.WithDescription(description),
		),
	}
}

func searchContextFromInvocation(invocation *agent.Invocation) ([]knowledge.ConversationMessage, string, string) {
	if invocation == nil || invocation.Session == nil {
		return nil, "", ""
	}
	sess := invocation.Session
	sess.EventMu.RLock()
	defer sess.EventMu.RUnlock()

	history := make([]knowledge.ConversationMessage, 0, defaultSearchHistorySize)
	for i := len(sess.Events) - 1; i >= 0 && len(history) < defaultSearchHistorySize; i-- {
		msg, ok := conversationMessageFromEvent(&sess.Events[i])
		if !ok {
			continue
		}
		history = append(history, msg)
	}
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}
	return history, sess.UserID, sess.ID
}

func conversationMessageFromEvent(evt *event.Event) (knowledge.ConversationMessage, bool) {
	if evt == nil {
		return knowledge.ConversationMessage{}, false
	}
	resp := evt.Response
	if resp == nil || resp.IsPartial || resp.IsToolCallResponse() || resp.IsToolResultResponse() {
		return knowledge.ConversationMessage{}, false
	}
	for _, choice := range resp.Choices {
		msg := choice.Message
		if msg.Role != model.RoleUser && msg.Role != model.RoleAssistant {
			continue
		}
		content := strings.TrimSpace(msg.Content)
		if content == "" {
			var textParts []string
			for _, part := range msg.ContentParts {
				if part.Type == model.ContentTypeText && part.Text != nil {
					t := strings.TrimSpace(*part.Text)
					if t != "" {
						textParts = append(textParts, t)
					}
				}
			}
			content = strings.Join(textParts, "\n")
			if content == "" {
				continue
			}
		}
		return knowledge.ConversationMessage{
			Role:      string(msg.Role),
			Content:   content,
			Timestamp: evt.Timestamp.Unix(),
		}, true
	}
	return knowledge.ConversationMessage{}, false
}

func composeAgenticToolDescription(toolDescription, filterInfo string) string {
	toolDescription = strings.TrimSpace(toolDescription)
	filterInfo = strings.TrimSpace(filterInfo)

	base := toolDescription
	if base == "" {
		base = agenticFilterPromptIntro
	}

	filterAppendix := strings.TrimSpace(strings.TrimPrefix(filterInfo, agenticFilterPromptIntro))
	if filterAppendix == "" {
		filterAppendix = metadataFilterHint
	}

	return fmt.Sprintf("%s\n\n== FILTER GUIDANCE ==\n\n%s", base, filterAppendix)
}

// applyPostProcessor runs the optional ResultPostProcessor on resp. Passing a
// nil processor returns resp unchanged, so callers can always write
// `return applyPostProcessor(ctx, resp, opt.postProcessor), nil` without an
// extra nil check.
// 对响应执行可选后处理；处理器为 nil 时原样返回，调用方无需额外判空。
func applyPostProcessor(ctx context.Context, resp *KnowledgeSearchResponse, p ResultPostProcessor) *KnowledgeSearchResponse {
	if p == nil {
		return resp
	}
	return p(ctx, resp)
}

// convertSearchResults converts knowledge.SearchResult to KnowledgeSearchResponse.
// 将知识库搜索结果转换为工具响应。
func convertSearchResults(
	result *knowledge.SearchResult,
	excludeKeys map[string]struct{},
	includeContent bool,
) (*KnowledgeSearchResponse, error) {
	if result == nil || len(result.Documents) == 0 {
		return nil, errors.New("no relevant information found")
	}

	documents := make([]*DocumentResult, 0, len(result.Documents))
	for _, doc := range result.Documents {
		text := ""
		if includeContent {
			text = doc.Document.Content
		}
		documents = append(documents, &DocumentResult{
			ID:       doc.Document.ID,
			Text:     text,
			Metadata: filterMetadata(doc.Document.Metadata, excludeKeys),
			Score:    doc.Score,
		})
	}

	return &KnowledgeSearchResponse{
		Documents: documents,
		Message:   fmt.Sprintf("Found %d relevant document(s)", len(documents)),
	}, nil
}

// convertMetadataToFilterCondition converts a metadata map to UniversalFilterCondition.
// 将元数据映射转换为通用过滤条件。
func convertMetadataToFilterCondition(metadata map[string]any) *searchfilter.UniversalFilterCondition {
	if len(metadata) == 0 {
		return nil
	}

	var conditions []*searchfilter.UniversalFilterCondition
	for k, v := range metadata {
		conditions = append(conditions, &searchfilter.UniversalFilterCondition{
			Field:    k,
			Operator: searchfilter.OperatorEqual,
			Value:    v,
		})
	}

	if len(conditions) == 0 {
		return nil
	}
	if len(conditions) == 1 {
		return conditions[0]
	}

	return &searchfilter.UniversalFilterCondition{
		Operator: searchfilter.OperatorAnd,
		Value:    conditions,
	}
}

// mergeFilterConditions merges multiple filter conditions using AND logic.
// All non-nil conditions are combined with AND operator.
// Returns nil if all conditions are nil.
// 用逻辑与合并所有非 nil 条件，全部为 nil 时返回 nil。
func mergeFilterConditions(
	conditions ...*searchfilter.UniversalFilterCondition,
) *searchfilter.UniversalFilterCondition {
	var nonNilConditions []*searchfilter.UniversalFilterCondition
	for _, cond := range conditions {
		if cond != nil {
			nonNilConditions = append(nonNilConditions, cond)
		}
	}

	if len(nonNilConditions) == 0 {
		return nil
	}
	if len(nonNilConditions) == 1 {
		return nonNilConditions[0]
	}

	return &searchfilter.UniversalFilterCondition{
		Operator: searchfilter.OperatorAnd,
		Value:    nonNilConditions,
	}
}

// filterMetadata removes internal metadata keys with MetaPrefix from the metadata map.
// Keys present in excludeKeys are additionally stripped, regardless of prefix.
// 删除带内部前缀的元数据键，额外排除列表中的键不论前缀也一并删除。
func filterMetadata(metadata map[string]any, excludeKeys map[string]struct{}) map[string]any {
	if metadata == nil {
		return nil
	}
	filtered := make(map[string]any)
	for k, v := range metadata {
		if _, excluded := excludeKeys[k]; excluded {
			continue
		}
		if !strings.HasPrefix(k, source.MetaPrefix) ||
			k == source.MetaChunkIndex ||
			k == source.MetaLocations ||
			k == source.MetaMarkdownHeaderPath ||
			k == source.MetadataDenseScore ||
			k == source.MetadataSparseScore {
			filtered[k] = v
		}
	}
	return filtered
}

func generateAgenticFilterPrompt(agenticFilterInfo map[string][]any) string {
	if len(agenticFilterInfo) == 0 {
		return agenticFilterPromptIntro
	}

	// Build list of valid filter keys
	// 构建有效过滤键列表。
	keys := make([]string, 0, len(agenticFilterInfo))
	for k := range agenticFilterInfo {
		keys = append(keys, k)
	}
	keysStr := fmt.Sprintf("%v", keys)

	var b strings.Builder

	fmt.Fprintf(&b, `%s Available filters: %s.

Filter Usage:
- Query: Can be empty when using only metadata filters
- Filter: Use "filter" field with standard operators (lowercase): eq, ne, gt, gte, lt, lte, in, not in, like, not like, between, and, or
- Field names: Use the EXACT field names from available filters. Some fields have "metadata." prefix (for document metadata), some don't (for system/custom fields). Always use the field name exactly as shown.

Filter Examples (use double quotes for JSON):
- Single: {"field": "metadata.category", "operator": "eq", "value": "documentation"}
- OR: {"operator": "or", "value": [{"field": "metadata.type", "operator": "eq", "value": "golang"}, {"field": "metadata.type", "operator": "eq", "value": "llm"}]}
- AND: {"operator": "and", "value": [{"field": "metadata.category", "operator": "eq", "value": "doc"}, {"field": "metadata.topic", "operator": "eq", "value": "programming"}]}
- IN: {"field": "metadata.type", "operator": "in", "value": ["golang", "llm", "wiki"]}
- System field (no prefix): {"field": "id", "operator": "eq", "value": "doc-123"}

Note: For logical operators (and/or), use "value" field to specify an array of sub-conditions.

Available Filter Values:
`, agenticFilterPromptIntro, keysStr)

	// Separate keys with and without predefined values
	// 按是否有预定义值分组。
	var keysWithValues []string
	var keysWithoutValues []string
	for k, v := range agenticFilterInfo {
		if len(v) == 0 {
			keysWithoutValues = append(keysWithoutValues, k)
		} else {
			keysWithValues = append(keysWithValues, fmt.Sprintf("  - %s: %v", k, v))
		}
	}

	// Print keys with predefined values first
	// 先输出有预定义值的键。
	if len(keysWithValues) > 0 {
		fmt.Fprintf(&b, "\nFields with predefined values (use exact values only):\n")
		for _, line := range keysWithValues {
			fmt.Fprintf(&b, "%s\n", line)
		}
	}

	// Print keys without predefined values
	// 输出没有预定义值的键。
	if len(keysWithoutValues) > 0 {
		fmt.Fprintf(&b, "\nFields accepting any value:\n")
		for _, k := range keysWithoutValues {
			fmt.Fprintf(&b, "  - %s\n", k)
		}
	}

	return b.String()
}
