// Package gemini provides Gemini embedder implementation.
// gemini 包实现 Gemini 文本嵌入器。
package gemini

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"

	"google.golang.org/genai"

	itelemetry "github.com/aqcool/cool-agent-go/internal/telemetry"
	"github.com/aqcool/cool-agent-go/knowledge/embedder"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/telemetry/trace"
)

// Verify that Embedder implements the embedder.Embedder interface.
// 检查嵌入器是否满足通用嵌入接口。
var _ embedder.Embedder = (*Embedder)(nil)

const (
	// DefaultModel is the default Gemini embedding model.
	// 默认 Gemini 嵌入模型。
	DefaultModel = ModelGeminiEmbedding001
	// DefaultDimensions is the default embedding dimension.
	// 默认嵌入维数。
	DefaultDimensions = 1536
	// DefaultTaskType is the default task type.
	// 默认任务类型。
	DefaultTaskType = TaskTypeRetrievalQuery
	// DefaultRole is the default role.
	// 默认角色。
	DefaultRole = genai.RoleUser

	// ModelGeminiEmbeddingExp0307 represents the gemini-embedding-exp-03-07 model.
	// 表示 Gemini 3 月 7 日的实验版嵌入模型。
	ModelGeminiEmbeddingExp0307 = "gemini-embedding-exp-03-07"
	// ModelGeminiEmbedding001 represents the gemini-embedding-001 model.
	// 表示 Gemini 001 嵌入模型。
	ModelGeminiEmbedding001 = "gemini-embedding-001"

	// TaskTypeSemanticSimilarity is a task type for assessing text similarity.
	// Applicable scenarios examples: recommendation systems, duplicate detection.
	// 用于评估文本语义相似度，例如推荐和重复内容检测。
	TaskTypeSemanticSimilarity = "SEMANTIC_SIMILARITY"
	// TaskTypeClassification is a task type for classifying texts according to preset labels.
	// Applicable scenarios examples: sentiment analysis, spam detection.
	// 按预设标签分类文本，例如情感分析和垃圾信息检测。
	TaskTypeClassification = "CLASSIFICATION"
	// TaskTypeClustering is a task type for clustering texts based on their similarities.
	// Applicable scenarios examples: document organization, market research, anomaly detection.
	// 按文本相似度进行聚类，适用于文档整理、市场调研和异常检测。
	TaskTypeClustering = "CLUSTERING"
	// TaskTypeRetrievalDocument is a task type for document search.
	// Applicable scenarios examples: indexing articles, books, web pages for search.
	// 用于文档检索，例如为文章、书籍和网页建立索引。
	TaskTypeRetrievalDocument = "RETRIEVAL_DOCUMENT"
	// TaskTypeRetrievalQuery is a task type for general search queries.
	// Use RETRIEVAL_QUERY for queries and RETRIEVAL_DOCUMENT for documents to be retrieved.
	// Applicable scenarios examples: custom search.
	// 通用检索时查询使用 RETRIEVAL_QUERY，待检索文档使用 RETRIEVAL_DOCUMENT，例如自定义搜索。
	TaskTypeRetrievalQuery = "RETRIEVAL_QUERY"
	// TaskTypeCodeRetrievalQuery is a task type for retrieval of code blocks based on natural language queries.
	// Use CODE_RETRIEVAL_QUERY for queries and RETRIEVAL_DOCUMENT for code blocks to be retrieved.
	// Applicable scenarios examples: code suggestions, code search.
	// 按自然语言查找代码时，查询使用 CODE_RETRIEVAL_QUERY，代码块使用文档检索类型，适用于代码建议和搜索。
	TaskTypeCodeRetrievalQuery = "CODE_RETRIEVAL_QUERY"
	// TaskTypeQuestionAnswering is a task type for questions in a question-answering system.
	// Use QUESTION_ANSWERING for questions and RETRIEVAL_DOCUMENT for documents to be retrieved.
	// Applicable scenarios examples: chatbot.
	// 在问答系统中，问题使用 QUESTION_ANSWERING，待查文档使用文档检索类型，例如聊天机器人。
	TaskTypeQuestionAnswering = "QUESTION_ANSWERING"
	// TaskTypeFactVerification is a task type for statements that need to be verified.
	// Use FACT_VERIFICATION for the target text and RETRIEVAL_DOCUMENT for documents to be retrieved.
	// Applicable scenarios examples: automated fact-checking systems.
	// 自动核查事实时，待验证陈述使用 FACT_VERIFICATION，证据文档使用文档检索类型。
	TaskTypeFactVerification = "FACT_VERIFICATION"

	// GoogleAPIKeyEnv is the environment variable name for the Google API key.
	// nolint:gosec // This is just the environment variable name, not a hardcoded credential.
	// 存放 Google API 密钥的环境变量名，这里不是硬编码凭据。
	GoogleAPIKeyEnv = "GOOGLE_API_KEY"
)

// Embedder implements the embedder.Embedder interface for Gemini API.
// 通过 Gemini API 实现文本嵌入接口。
type Embedder struct {
	client         *genai.Client             `desc:"服务客户端"`
	model          string                    `desc:"模型"`
	dimensions     int                       `desc:"向量维数"`
	taskType       string                    `desc:"任务类型"`
	title          string                    `desc:"文档标题"`
	apiKey         string                    `desc:"服务访问密钥"`
	role           genai.Role                `desc:"消息角色"`
	clientOptions  *genai.ClientConfig       `desc:"客户端配置选项"`
	requestOptions *genai.EmbedContentConfig `desc:"请求选项"`
}

// Option represents a functional option for configuring the Embedder.
// 配置嵌入器的函数式选项。
type Option func(*Embedder)

// WithModel sets the embedding model to use.
// 设置使用的嵌入模型。
func WithModel(model string) Option {
	return func(e *Embedder) {
		e.model = model
	}
}

// WithDimensions sets the number of dimensions for the embedding.
// 设置输出向量维数。
func WithDimensions(dimensions int) Option {
	return func(e *Embedder) {
		e.dimensions = dimensions
	}
}

// WithTaskType sets the task type to optimize embedding results.
// Choosing the appropriate task type can improve accuracy and efficiency.
// 设置嵌入任务类型；选择合适的类型可提高准确率和效率。
func WithTaskType(taskType string) Option {
	return func(e *Embedder) {
		e.taskType = taskType
	}
}

// WithTitle sets the title for the text.
// Only applicable when TaskType is RETRIEVAL_DOCUMENT.
// 设置文本标题，仅适用于文档检索任务。
func WithTitle(title string) Option {
	return func(e *Embedder) {
		e.title = title
	}
}

// WithAPIKey sets the Google API key.
// If not provided, will use GOOGLE_API_KEY environment variable.
// APIKey priority: WithClientOptions > WithAPIKey > GOOGLE_API_KEY environment variable.
// 设置 Google API 密钥，优先级依次为客户端选项、显式密钥和 GOOGLE_API_KEY 环境变量。
func WithAPIKey(apiKey string) Option {
	return func(e *Embedder) {
		e.apiKey = apiKey
	}
}

// WithRole sets the role when generating embeddings content.
// 设置生成嵌入内容时的角色。
func WithRole(role genai.Role) Option {
	return func(e *Embedder) {
		e.role = role
	}
}

// WithClientOptions sets additional options for the Gemini client config.
// APIKey priority: WithClientOptions > WithAPIKey > GOOGLE_API_KEY environment variable.
// 设置 Gemini 客户端附加配置，其中的密钥优先于显式密钥和环境变量。
func WithClientOptions(clientOptions *genai.ClientConfig) Option {
	return func(e *Embedder) {
		c := *clientOptions
		e.clientOptions = &c
	}
}

// WithRequestOptions sets additional options for the Gemini client requests.
// 设置 Gemini 请求的附加选项。
func WithRequestOptions(requestOptions *genai.EmbedContentConfig) Option {
	return func(e *Embedder) {
		r := *requestOptions
		e.requestOptions = &r
	}
}

// New creates a new Gemini embedder with the given options.
// 按选项创建 Gemini 嵌入器。
func New(ctx context.Context, opts ...Option) (*Embedder, error) {
	// Create embedder with defaults.
	// 采用默认值创建嵌入器。
	e := &Embedder{
		model:          DefaultModel,
		dimensions:     DefaultDimensions,
		taskType:       DefaultTaskType,
		role:           DefaultRole,
		apiKey:         os.Getenv(GoogleAPIKeyEnv),
		clientOptions:  &genai.ClientConfig{},
		requestOptions: &genai.EmbedContentConfig{},
	}
	// Apply functional options.
	// 应用函数式选项。
	for _, opt := range opts {
		opt(e)
	}
	// Build client options.
	// 构建客户端配置。
	if e.clientOptions.APIKey == "" {
		e.clientOptions.APIKey = e.apiKey
	}
	if e.clientOptions.APIKey == "" {
		return nil, fmt.Errorf("GOOGLE_API_KEY is not provided")
	}
	// Create Gemini client.
	// 创建 Gemini 客户端。
	client, err := genai.NewClient(ctx, e.clientOptions)
	if err != nil {
		return nil, err
	}
	e.client = client
	return e, nil
}

// GetEmbedding implements the embedder.Embedder interface.
// It generates an embedding vector for the given text.
// 实现文本嵌入接口，为指定文本生成向量。
func (e *Embedder) GetEmbedding(ctx context.Context, text string) ([]float64, error) {
	response, err := e.response(ctx, text)
	if err != nil {
		return nil, err
	}
	// Extract embedding from response.
	// 从响应中取出嵌入向量。
	if len(response.Embeddings) == 0 || len(response.Embeddings[0].Values) == 0 {
		log.WarnContext(ctx, "received empty embedding response from Gemini API")
		return []float64{}, nil
	}
	embedding := make([]float64, len(response.Embeddings[0].Values))
	for i, v := range response.Embeddings[0].Values {
		embedding[i] = float64(v)
	}
	return embedding, nil
}

// GetEmbeddingWithUsage implements the embedder.Embedder interface.
// It generates an embedding vector for the given text and returns usage information.
// 为指定文本生成向量并返回用量。
func (e *Embedder) GetEmbeddingWithUsage(ctx context.Context, text string) ([]float64, map[string]any, error) {
	response, err := e.response(ctx, text)
	if err != nil {
		return nil, nil, err
	}
	usage := make(map[string]any)
	if response.Metadata != nil {
		usage["billable_character_count"] = response.Metadata.BillableCharacterCount
	}
	// Extract embedding from response.
	// 从响应中取出嵌入向量。
	if len(response.Embeddings) == 0 || len(response.Embeddings[0].Values) == 0 {
		log.WarnContext(ctx, "received empty embedding response from Gemini API")
		return []float64{}, nil, nil
	}
	embedding := make([]float64, len(response.Embeddings[0].Values))
	for i, v := range response.Embeddings[0].Values {
		embedding[i] = float64(v)
	}
	return embedding, usage, nil
}

// GetDimensions implements the embedder.Embedder interface.
// It returns the number of dimensions in the embedding vectors.
// 返回嵌入向量的维数。
func (e *Embedder) GetDimensions() int {
	return e.dimensions
}

func (e *Embedder) response(ctx context.Context, text string) (rsp *genai.EmbedContentResponse, err error) {
	if text == "" {
		return nil, fmt.Errorf("text cannot be empty")
	}
	ctx, span := trace.Tracer.Start(ctx, fmt.Sprintf("%s %s", itelemetry.OperationEmbeddings, e.model))
	embeddingAttributes := &itelemetry.EmbeddingAttributes{
		RequestEncodingFormat: &e.requestOptions.MIMEType,
		RequestModel:          e.model,
		Dimensions:            e.dimensions,
	}
	defer func() {
		embeddingAttributes.Error = err
		itelemetry.TraceEmbedding(span, embeddingAttributes)
		span.End()
	}()
	// Remove the `models/` prefix from the model id if it exists.
	// 移除模型标识开头的 models/ 前缀（如有）。
	model := strings.TrimPrefix(e.model, "models/")
	// Create content from text.
	// 根据文本构造内容。
	content := genai.NewContentFromText(text, e.role)
	// Create request.
	// 创建请求。
	request := *e.requestOptions
	if request.OutputDimensionality == nil {
		// Check for integer overflow before conversion.
		// 转换前检查整数溢出。
		if e.dimensions > math.MaxInt32 || e.dimensions < math.MinInt32 {
			return nil, fmt.Errorf("dimensions value %d is out of range for int32", e.dimensions)
		}
		d := int32(e.dimensions)
		request.OutputDimensionality = &d
	}
	if request.TaskType == "" {
		request.TaskType = e.taskType
	}
	if request.Title == "" {
		request.Title = e.title
	}

	// Call Gemini embeddings API.
	// 调用 Gemini 嵌入接口。
	return e.client.Models.EmbedContent(ctx, model, []*genai.Content{content}, &request)
}
