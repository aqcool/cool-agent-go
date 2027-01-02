package code

import (
	//nolint:gosec // Used only for stable graph IDs, not cryptographic security. 仅生成稳定的图标识，不用于安全用途。
	"crypto/sha1"
	"encoding/hex"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code/internal/golang"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code/internal/python"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

// codeLanguageSpec describes one programming language for graph source parsing.
// 描述图数据源解析的一种编程语言。
type codeLanguageSpec struct {
	parser     codeast.DirectoryParser `desc:"目录解析器"`
	ext        string                  `desc:"文件扩展名"`
	skipSuffix string                  `desc:"排除的文件后缀"`
	skipPrefix string                  `desc:"排除的文件前缀"`
	skipNames  []string                `desc:"跳过的文件名"`
}

var supportedCodeLanguages = []codeLanguageSpec{
	{parser: golang.NewParser(golang.WithEdgeAnalysis(true)), ext: ".go", skipSuffix: "_test.go"},
	{parser: python.NewParser(), ext: ".py", skipPrefix: "test_", skipNames: []string{"conftest.py", "setup.py"}},
}

func absoluteAllowedPaths(repoRoot string, allowed map[string]struct{}) []string {
	if len(allowed) == 0 {
		return nil
	}
	paths := make([]string, 0, len(allowed))
	for relPath := range allowed {
		if relPath == "" {
			continue
		}
		paths = append(paths, filepath.Join(repoRoot, filepath.FromSlash(relPath)))
	}
	slices.Sort(paths)
	return paths
}

func graphDataFromCodeAST(
	result *codeast.Result,
	repoRoot string,
	info *repoInfo,
	allowedGoPaths map[string]struct{},
) *graph.Data {
	if result == nil {
		return &graph.Data{}
	}
	baseMetadata := baseMetadata(info)
	namespace := repoGraphNamespace(info)
	nodeMap := make(map[string]*graph.Node)
	edgeMap := make(map[string]*graph.Edge)
	keptSymbols := make(map[string]struct{})
	symbolIDs := make(map[string]string)
	symbolNodeKeys := make(map[string]string)

	for _, astNode := range result.Nodes {
		if astNode == nil || astNode.ID == "" {
			continue
		}
		relPath := toRelativeRepoPath(repoRoot, astNode.FilePath)
		if _, ok := allowedGoPaths[relPath]; !ok {
			continue
		}
		nodeKey := repoGraphNodeKey(namespace, "symbol", astNode.ID)
		nodeID := generatedGraphID("node", nodeKey)
		keptSymbols[astNode.ID] = struct{}{}
		symbolIDs[astNode.ID] = nodeID
		symbolNodeKeys[astNode.ID] = nodeKey
		nodeMap[nodeID] = graphNodeFromCodeAST(astNode, nodeID, relPath, baseMetadata)
	}

	// Build indexes for fuzzy symbol resolution (handles Python re-export paths).
	// 构建模糊符号解析索引，支持 Python 重新导出路径。
	shortNameIndex := buildShortNameIndex(keptSymbols)

	for _, astEdge := range result.Edges {
		if astEdge == nil || astEdge.FromID == "" || astEdge.ToID == "" || astEdge.Type == "" {
			continue
		}
		resolvedFrom := resolveSymbolID(astEdge.FromID, keptSymbols, shortNameIndex)
		if resolvedFrom == "" {
			continue
		}
		resolvedTo := resolveTargetSymbolID(astEdge.ToID, resolvedFrom, keptSymbols, shortNameIndex)
		if resolvedTo == "" {
			continue
		}
		fromID := symbolIDs[resolvedFrom]
		toID := symbolIDs[resolvedTo]
		edgeKey := repoGraphEdgeKey(symbolNodeKeys[resolvedFrom], string(astEdge.Type), symbolNodeKeys[resolvedTo])
		edgeID := generatedGraphID("edge", edgeKey)
		edgeMap[edgeID] = &graph.Edge{
			ID:       edgeID,
			FromID:   fromID,
			ToID:     toID,
			Type:     string(astEdge.Type),
			Metadata: maps.Clone(astEdge.Metadata),
		}
		if edgeMap[edgeID].Metadata == nil {
			edgeMap[edgeID].Metadata = make(map[string]any)
		}
		edgeMap[edgeID].Metadata["builder"] = "repo_graph_source"
	}

	nodes := make([]*graph.Node, 0, len(nodeMap))
	for _, node := range nodeMap {
		nodes = append(nodes, node)
	}
	edges := make([]*graph.Edge, 0, len(edgeMap))
	for _, edge := range edgeMap {
		edges = append(edges, edge)
	}
	return &graph.Data{Nodes: nodes, Edges: edges}
}

func graphNodeFromCodeAST(
	astNode *codeast.Node,
	nodeID string,
	relPath string,
	baseMetadata map[string]any,
) *graph.Node {
	metadata := maps.Clone(baseMetadata)
	if metadata == nil {
		metadata = make(map[string]any)
	}
	metadata[codeast.TrpcAstMetaPrefix+"type"] = string(astNode.Type)
	metadata[codeast.TrpcAstMetaPrefix+"name"] = astNode.Name
	metadata[codeast.TrpcAstMetaPrefix+"full_name"] = astNode.FullName
	metadata[codeast.TrpcAstMetaPrefix+"language"] = string(astNode.Language)
	metadata[codeast.TrpcAstMetaPrefix+"scope"] = string(astNode.Scope)
	metadata[codeast.TrpcAstMetaPrefix+"file_path"] = relPath
	metadata[codeast.TrpcAstMetaPrefix+"line_start"] = astNode.LineStart
	metadata[codeast.TrpcAstMetaPrefix+"line_end"] = astNode.LineEnd
	metadata[codeast.TrpcAstMetaPrefix+"signature"] = astNode.Signature
	if astNode.Package != "" {
		metadata[codeast.TrpcAstMetaPrefix+"package"] = astNode.Package
	}
	if astNode.Comment != "" {
		metadata[codeast.TrpcAstMetaPrefix+"comment"] = astNode.Comment
	}
	for k, v := range astNode.Metadata {
		metadata[codeast.TrpcAstMetaPrefix+k] = v
	}
	metadata[source.MetaFilePath] = relPath
	metadata[source.MetaChunkIndex] = astNode.ChunkIndex
	metadata[source.MetaContentLength] = len([]rune(astNode.Code))
	delete(metadata, source.MetaRepoURL)
	delete(metadata, source.MetaRepoPath)
	delete(metadata, codeast.TrpcAstMetaPrefix+"go_type_kind")

	return &graph.Node{
		ID:       nodeID,
		Name:     astNode.Name,
		Content:  astNode.Code,
		Metadata: metadata,
	}
}

func repoGraphNamespace(info *repoInfo) string {
	if info == nil {
		return "repo:unknown#default"
	}
	repoKey := info.name
	if repoKey == "" {
		repoKey = "unknown"
	}
	targetKind := info.targetKind
	if targetKind == "" {
		targetKind = "default"
	}
	revision := targetKind
	if info.branch != "" {
		revision += ":" + info.branch
	}
	return "repo:" + repoKey + "#" + revision
}

func repoGraphNodeKey(namespace, kind, value string) string {
	if value == "" {
		return namespace + "#" + kind
	}
	return namespace + "#" + kind + ":" + value
}

func generatedGraphID(kind, key string) string {
	// #nosec G401 -- this is a deterministic graph ID, not a security hash.
	// 此处用于生成确定性图标识，并非安全哈希。
	sum := sha1.Sum([]byte(key))
	return kind + ":" + hex.EncodeToString(sum[:12])
}

func repoGraphEdgeKey(fromID, edgeType, toID string) string {
	return fromID + "::" + edgeType + "::" + toID
}

func graphNodeFromDocumentChunk(
	doc *document.Document,
	nodeID string,
	relPath string,
	chunkIndex int,
	baseMetadata map[string]any,
) *graph.Node {
	metadata := maps.Clone(baseMetadata)
	if metadata == nil {
		metadata = make(map[string]any)
	}
	metadata[source.MetaFilePath] = relPath
	metadata[source.MetaChunkIndex] = chunkIndex
	metadata[source.MetaContentLength] = len([]rune(doc.Content))
	if doc.Metadata != nil {
		for k, v := range doc.Metadata {
			if k == source.MetaRepoURL || k == source.MetaRepoPath || k == source.MetaFilePath || k == source.MetaURI || k == source.MetaSource {
				continue
			}
			metadata[k] = v
		}
	}
	name := doc.Name
	if name == "" {
		name = relPath
	}
	return &graph.Node{
		ID:       nodeID,
		Name:     name,
		Content:  doc.Content,
		Metadata: metadata,
	}
}

// buildShortNameIndex creates a mapping from the last segment of a symbol ID
// (e.g. "AgentABC" from "pkg.mod.AgentABC") to all matching full IDs.
// 按符号标识的最后一段建立索引，记录所有匹配的完整标识。
func buildShortNameIndex(keptSymbols map[string]struct{}) map[string][]string {
	index := make(map[string][]string, len(keptSymbols))
	for id := range keptSymbols {
		short := symbolShortName(id)
		if short != "" {
			index[short] = append(index[short], id)
		}
	}
	return index
}

// resolveSymbolID attempts to find the canonical symbol ID for a given raw ID.
// It first tries exact match, then falls back to prefix-based short-name matching.
// Fuzzy matching requires both a short-name hit AND a package-prefix relationship,
// preventing false-positive edges from unrelated symbols that share a name.
// 先精确匹配，再按短名称和包路径前缀查找规范标识；两者都匹配才可建边，避免关联无关的同名符号。
func resolveSymbolID(rawID string, keptSymbols map[string]struct{}, shortNameIndex map[string][]string) string {
	if _, ok := keptSymbols[rawID]; ok {
		return rawID
	}

	// Require path context for fuzzy matching. A bare short name like "BaseModel"
	// (no dot) has no package information to anchor the match and could incorrectly
	// resolve to an unrelated symbol that happens to share the same name.
	// 模糊匹配必须有路径上下文，只有短名称时无法区分不同包的同名符号。
	if !strings.Contains(rawID, ".") {
		return ""
	}

	short := symbolShortName(rawID)
	if short == "" {
		return ""
	}
	candidates := shortNameIndex[short]
	if len(candidates) == 0 {
		return ""
	}

	// Require prefix relationship: the rawID's package prefix must be a prefix
	// of the candidate's full path. This handles Python re-export paths where
	// e.g. "pkg.abc.AgentABC" should match "pkg.abc._agent.AgentABC", but rejects
	// "external.Client" -> "pkg.Client" where packages are unrelated.
	// 原始包路径须是候选路径的前缀，允许 Python 重新导出时省略内部模块，但拒绝无关包。
	prefix := symbolPrefix(rawID)
	if prefix == "" {
		return ""
	}
	var matched string
	for _, c := range candidates {
		if strings.HasPrefix(c, prefix+".") {
			if matched != "" {
				// ambiguous
				// 存在歧义。
				return ""
			}
			matched = c
		}
	}
	return matched
}

func resolveTargetSymbolID(rawID string, sourceID string, keptSymbols map[string]struct{}, shortNameIndex map[string][]string) string {
	if resolved := resolveSymbolID(rawID, keptSymbols, shortNameIndex); resolved != "" {
		return resolved
	}
	if rawID == "" || sourceID == "" || strings.Contains(rawID, ".") {
		return ""
	}
	for prefix := symbolPrefix(sourceID); prefix != ""; prefix = symbolPrefix(prefix) {
		candidate := prefix + "." + rawID
		if resolved := resolveSymbolID(candidate, keptSymbols, shortNameIndex); resolved != "" {
			return resolved
		}
	}
	return ""
}

func symbolShortName(id string) string {
	if idx := strings.LastIndex(id, "."); idx >= 0 && idx < len(id)-1 {
		return id[idx+1:]
	}
	return id
}

func symbolPrefix(id string) string {
	if idx := strings.LastIndex(id, "."); idx > 0 {
		return id[:idx]
	}
	return ""
}

type repoInfo struct {
	name, branch, targetKind string
}

func toRelativeRepoPath(repoRoot string, raw any) string {
	if raw == nil {
		return ""
	}
	path, ok := raw.(string)
	if !ok || strings.TrimSpace(path) == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		return filepath.ToSlash(filepath.Clean(path))
	}
	rel, err := filepath.Rel(repoRoot, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

func baseMetadata(info *repoInfo) map[string]any {
	m := map[string]any{source.MetaSource: source.TypeRepo}
	if info != nil {
		m[source.MetaRepoName] = info.name
		if info.branch != "" {
			m[source.MetaBranch] = info.branch
		}
	}
	return m
}
