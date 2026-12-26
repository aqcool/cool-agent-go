// Package codeast defines internal AST parsing abstractions shared by code-aware readers.
// codeast 包定义各代码读取器共享的内部语法树解析接口和类型。
package codeast

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// EntityType defines the type of code entity.
// 表示代码实体的类型。
type EntityType string

const (
	// EntityFunction represents a standalone function declaration.
	// 独立函数声明。
	EntityFunction EntityType = "Function"
	// EntityMethod represents a method bound to a receiver type.
	// 绑定到接收者类型的方法。
	EntityMethod EntityType = "Method"
	// EntityStruct represents a struct type declaration.
	// 结构体类型声明。
	EntityStruct EntityType = "Struct"
	// EntityInterface represents an interface type declaration.
	// 接口类型声明。
	EntityInterface EntityType = "Interface"
	// EntityVariable represents a variable or constant declaration.
	// 变量或常量声明。
	EntityVariable EntityType = "Variable"
	// EntityAlias represents a type alias declaration.
	// 类型别名声明。
	EntityAlias EntityType = "Alias"
	// EntityPackage represents a package-level grouping node.
	// 包级分组节点。
	EntityPackage EntityType = "Package"
	// EntityClass represents a class declaration in class-based languages.
	// 面向类的语言中的类声明。
	EntityClass EntityType = "Class"
	// EntityModule represents a module declaration, such as in Python.
	// 模块声明，例如 Python 模块。
	EntityModule EntityType = "Module"
	// EntityNamespace represents a namespace declaration, such as in C++.
	// 命名空间声明，例如 C++ 命名空间。
	EntityNamespace EntityType = "Namespace"
	// EntityTemplate represents a template declaration in C++.
	// C++ 模板声明。
	EntityTemplate EntityType = "Template"
	// EntityEnum represents an enum declaration.
	// 枚举声明。
	EntityEnum EntityType = "Enum"
	// EntityService represents a proto service declaration.
	// 协议服务声明。
	EntityService EntityType = "Service"
	// EntityRPC represents a proto RPC declaration.
	// 协议远程调用声明。
	EntityRPC EntityType = "RPC"
	// EntityMessage represents a proto message declaration.
	// 协议消息声明。
	EntityMessage EntityType = "Message"
	// EntityDocument represents a non-code document node.
	// 表示非代码文档节点。
	EntityDocument EntityType = "Document"
)

// RelationType defines the relationship between entities.
// 定义实体间的关系。
type RelationType string

const (
	// RelationCalls marks a call-site dependency between code entities.
	// 表示代码实体间的调用依赖。
	RelationCalls RelationType = "CALLS"
	// RelationMethod links a receiver type to one of its methods.
	// 关联接收者类型及其方法。
	RelationMethod RelationType = "METHOD"
	// RelationField links a composite type to one of its fields.
	// 关联复合类型及其字段。
	RelationField RelationType = "FIELD"
	// RelationImplements marks that a type implements an interface.
	// 表示类型实现了接口。
	RelationImplements RelationType = "IMPLEMENTS"
	// RelationParam links a callable entity to one of its parameters.
	// 关联可调用实体及其参数。
	RelationParam RelationType = "PARAM"
	// RelationReturns links a callable entity to one of its return values.
	// 关联可调用实体及其返回值。
	RelationReturns RelationType = "RETURNS"
	// RelationAliasOf links a type alias to its target type.
	// 关联类型别名及其目标类型。
	RelationAliasOf RelationType = "ALIAS_OF"
	// RelationTyped links a declaration to its referenced type.
	// 关联声明及其引用的类型。
	RelationTyped RelationType = "TYPE"
	// RelationImports marks an import dependency between files or modules.
	// 表示文件或模块间的导入依赖。
	RelationImports RelationType = "IMPORTS"
	// RelationInherits marks an inheritance relationship.
	// 表示继承关系。
	RelationInherits RelationType = "INHERITS"
	// RelationContains marks a namespace-style containment relationship.
	// 表示命名空间式的包含关系。
	RelationContains RelationType = "CONTAINS"
)

// MetadataKeyCodeChunkIndex stores the code chunk index in node metadata.
// MetadataKeyReceiverType stores the receiver type for method nodes.
// MetadataKeyScope stores the retrieval scope label.
// MetadataKeyLanguage stores the language label.
// 这些元数据键依次记录代码分块索引、方法接收者类型、检索范围和语言。
const (
	MetadataKeyCodeChunkIndex string = "code_chunk_index"
	MetadataKeyReceiverType   string = "receiver_type"
	MetadataKeyScope          string = "scope"
	MetadataKeyLanguage       string = "language"
)

// TrpcAstMetaPrefix is the prefix for all metadata keys written by AST readers.
// AST 读取器写入的元数据键共用此前缀。
const TrpcAstMetaPrefix string = "trpc_ast_"

// Scope defines the search scope category.
// 定义检索范围类别。
type Scope string

const (
	// ScopeCode marks code entities intended for code-aware retrieval.
	// 标记供代码检索使用的实体。
	ScopeCode Scope = "code"
	// ScopeExample marks example or tutorial-style content.
	// 标记示例或教程内容。
	ScopeExample Scope = "example"
)

// Language defines the programming language.
// 定义编程语言。
type Language string

const (
	// LanguageGo identifies Go source code.
	// 标识 Go 源码。
	LanguageGo Language = "go"
	// LanguageCpp identifies C++ source code.
	// 标识 C++ 源码。
	LanguageCpp Language = "cpp"
	// LanguagePython identifies Python source code.
	// 标识 Python 源码。
	LanguagePython Language = "python"
	// LanguageProto identifies Protocol Buffers source code.
	// 标识 Protocol Buffers 源码。
	LanguageProto Language = "proto"
	// LanguageJavascript identifies JavaScript source code.
	// 标识 JavaScript 源码。
	LanguageJavascript Language = "javascript"
)

// Node represents a code entity in the graph.
// 表示图中的代码实体。
type Node struct {
	ID       string     `json:"id" desc:"唯一标识"`
	Type     EntityType `json:"type" desc:"代码实体类型"`
	Name     string     `json:"name" desc:"名称"`
	FullName string     `json:"full_name" desc:"完整限定名"`

	Scope    Scope    `json:"scope" desc:"作用域"`
	Language Language `json:"language" desc:"编程语言"`

	Signature string `json:"signature" desc:"声明签名"`
	Comment   string `json:"comment" desc:"源码注释"`
	Code      string `json:"code" desc:"代码片段"`

	FilePath   string `json:"file_path" desc:"文件路径"`
	LineStart  int    `json:"line_start" desc:"起始行号"`
	LineEnd    int    `json:"line_end" desc:"结束行号"`
	ChunkIndex int    `json:"chunk_index" desc:"分块索引"`

	RepoURL  string `json:"repo_url" desc:"仓库地址"`
	RepoName string `json:"repo_name" desc:"仓库名称"`
	Branch   string `json:"branch" desc:"仓库分支"`

	Package         string   `json:"package" desc:"所属包"`
	Namespace       string   `json:"namespace,omitempty" desc:"命名空间"`
	UsingNamespaces []string `json:"using_namespaces,omitempty" desc:"引用的命名空间"`
	Imports         []string `json:"imports,omitempty" desc:"导入的包"`

	Metadata map[string]any `json:"metadata" desc:"附加元数据"`

	Embedding     []float64 `json:"embedding,omitempty" desc:"嵌入向量"`
	SparseIndices []int32   `json:"sparse_indices,omitempty" desc:"稀疏向量非零分量索引"`
	SparseValues  []float32 `json:"sparse_values,omitempty" desc:"稀疏向量非零分量值"`
}

// Edge represents a directed relationship between two nodes.
// 表示节点间的有向关系。
type Edge struct {
	FromID   string         `json:"from_id" desc:"起点节点标识"`
	ToID     string         `json:"to_id" desc:"终点节点标识"`
	Type     RelationType   `json:"type" desc:"节点间的关系类型"`
	Metadata map[string]any `json:"metadata" desc:"附加元数据"`
}

// FileInfo contains file-level parse metadata produced alongside AST results.
// 保存 AST 解析时生成的文件级元数据。
type FileInfo struct {
	Name     string         `desc:"名称"`
	Language Language       `desc:"编程语言"`
	Package  string         `desc:"所属包"`
	Imports  []string       `desc:"导入的包"`
	Metadata map[string]any `desc:"附加元数据"`
}

// Result contains the full parse result for a source file or code unit.
// 保存源文件或代码单元的完整解析结果。
type Result struct {
	File  *FileInfo `desc:"文件信息"`
	Nodes []*Node   `desc:"图节点"`
	Edges []*Edge   `desc:"图的边"`
}

// DocumentPayload is a document-ready payload derived from AST parsing.
// 表示由 AST 解析结果生成的文档数据。
type DocumentPayload struct {
	Name          string         `desc:"名称"`
	Content       string         `desc:"正文"`
	Metadata      map[string]any `desc:"附加元数据"`
	EmbeddingText string         `desc:"生成嵌入向量的文本"`
}

// NodeDocumentPayloadOptions configures how AST nodes are mapped to document payloads.
// 配置 AST 节点到文档数据的映射。
type NodeDocumentPayloadOptions struct {
	BaseMetadata       map[string]any          `desc:"基础元数据"`
	ScopeBasePath      string                  `desc:"作用域基准路径"`
	FileInfo           *FileInfo               `desc:"文件信息"`
	FormatType         func(EntityType) string `desc:"格式化实体类型的函数"`
	BuildEmbeddingText func(*Node) string      `desc:"构造嵌入文本的函数"`
}

// NodesToDocumentPayloads converts a parse result into document payloads.
// 将解析结果转换为文档数据。
func NodesToDocumentPayloads(result *Result, opts NodeDocumentPayloadOptions) []*DocumentPayload {
	if result == nil {
		return nil
	}

	payloads := make([]*DocumentPayload, 0, len(result.Nodes))
	for _, node := range result.Nodes {
		payload := NodeToDocumentPayload(node, opts)
		if payload != nil {
			payloads = append(payloads, payload)
		}
	}
	return payloads
}

// NodeToDocumentPayload converts a single AST node into a document payload.
// 将单个 AST 节点转换为文档数据。
func NodeToDocumentPayload(node *Node, opts NodeDocumentPayloadOptions) *DocumentPayload {
	if node == nil {
		return nil
	}

	metadata := make(map[string]any)
	for k, v := range opts.BaseMetadata {
		metadata[k] = v
	}

	typeValue := string(node.Type)
	if opts.FormatType != nil {
		typeValue = opts.FormatType(node.Type)
	}

	metadata[TrpcAstMetaPrefix+"type"] = typeValue
	metadata[TrpcAstMetaPrefix+"name"] = node.Name
	metadata[TrpcAstMetaPrefix+"full_name"] = node.FullName
	metadata[TrpcAstMetaPrefix+"language"] = string(node.Language)
	metadata[TrpcAstMetaPrefix+"scope"] = string(resolveNodeScope(node, opts.ScopeBasePath))
	if node.Package != "" {
		metadata[TrpcAstMetaPrefix+"package"] = node.Package
	}
	if node.FilePath != "" {
		metadata[TrpcAstMetaPrefix+"file_path"] = node.FilePath
	}
	if node.LineStart > 0 {
		metadata[TrpcAstMetaPrefix+"line_start"] = node.LineStart
	}
	if node.LineEnd > 0 {
		metadata[TrpcAstMetaPrefix+"line_end"] = node.LineEnd
	}
	if node.Signature != "" {
		metadata[TrpcAstMetaPrefix+"signature"] = node.Signature
	}
	if node.Comment != "" {
		metadata[TrpcAstMetaPrefix+"comment"] = strings.TrimSpace(node.Comment)
	}

	imports := node.Imports
	if len(imports) == 0 && opts.FileInfo != nil {
		imports = opts.FileInfo.Imports
	}
	if len(imports) > 0 {
		metadata[TrpcAstMetaPrefix+"imports"] = append([]string(nil), imports...)
		metadata[TrpcAstMetaPrefix+"import_count"] = len(imports)
	}

	for k, v := range node.Metadata {
		metadata[TrpcAstMetaPrefix+k] = v
	}

	metadata["cool_agent_go_chunk_index"] = node.ChunkIndex
	metadata["cool_agent_go_chunk_size"] = utf8.RuneCountInString(node.Code)
	metadata["cool_agent_go_content_length"] = utf8.RuneCountInString(node.Code)

	payload := &DocumentPayload{
		Name:     node.Name,
		Content:  node.Code,
		Metadata: metadata,
	}
	if opts.BuildEmbeddingText != nil {
		payload.EmbeddingText = opts.BuildEmbeddingText(node)
	}
	return payload
}

func resolveNodeScope(node *Node, basePath string) Scope {
	if basePath == "" || node.FilePath == "" {
		return node.Scope
	}
	if node.Scope != "" && node.Scope != ScopeCode && node.Scope != ScopeExample {
		return node.Scope
	}
	if IsExamplePath(node.FilePath, basePath) {
		return ScopeExample
	}
	return ScopeCode
}

// IsExamplePath checks if a file path is under an example directory within a repository.
// 判断文件是否位于仓库的示例目录下。
func IsExamplePath(filePath string, basePath string) bool {
	checkPath := filePath
	if basePath != "" {
		relPath, err := filepath.Rel(basePath, filePath)
		if err == nil && !strings.HasPrefix(relPath, "..") {
			checkPath = relPath
		}
	}

	parts := splitPath(checkPath)
	for _, part := range parts {
		lower := strings.ToLower(part)
		if lower == "example" || lower == "examples" {
			return true
		}
	}
	return false
}

// splitPath splits a file path into its components.
// 拆分文件路径的各个部分。
func splitPath(path string) []string {
	var parts []string
	for path != "" {
		dir, file := filepath.Split(path)
		if file != "" {
			parts = append([]string{file}, parts...)
		}
		if dir == path {
			break
		}
		path = strings.TrimSuffix(dir, string(filepath.Separator))
	}
	return parts
}
