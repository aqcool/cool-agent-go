package code

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

func TestRepoGraphNamespace(t *testing.T) {
	tests := []struct {
		name string    `desc:"测试用例名称"`
		info *repoInfo `desc:"相关信息"`
		want string    `desc:"预期结果"`
	}{
		{
			name: "nil info returns unknown default",
			info: nil,
			want: "repo:unknown#default",
		},
		{
			name: "info with name and branch",
			info: &repoInfo{
				name:       "demo",
				branch:     "main",
				targetKind: "branch",
			},
			want: "repo:demo#branch:main",
		},
		{
			name: "info with name only",
			info: &repoInfo{
				name: "my-repo",
			},
			want: "repo:my-repo#default",
		},
		{
			name: "empty name falls back to unknown",
			info: &repoInfo{},
			want: "repo:unknown#default",
		},
		{
			name: "tag target kind without branch",
			info: &repoInfo{
				name:       "demo",
				targetKind: "tag",
			},
			want: "repo:demo#tag",
		},
		{
			name: "tag target kind with tag value",
			info: &repoInfo{
				name:       "demo",
				branch:     "v1.0.0",
				targetKind: "tag",
			},
			want: "repo:demo#tag:v1.0.0",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := repoGraphNamespace(tc.info)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestRepoGraphNodeKey(t *testing.T) {
	tests := []struct {
		name      string `desc:"测试用例名称"`
		namespace string `desc:"命名空间"`
		kind      string `desc:"节点种类"`
		value     string `desc:"取值"`
		want      string `desc:"预期结果"`
	}{
		{
			name:      "with value",
			namespace: "repo:example#default",
			kind:      "symbol",
			value:     "pkg.Func",
			want:      "repo:example#default#symbol:pkg.Func",
		},
		{
			name:      "without value",
			namespace: "repo:example#default",
			kind:      "symbol",
			value:     "",
			want:      "repo:example#default#symbol",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := repoGraphNodeKey(tc.namespace, tc.kind, tc.value)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestGeneratedGraphID(t *testing.T) {
	tests := []struct {
		name string `desc:"测试用例名称"`
		kind string `desc:"节点种类"`
		key  string `desc:"键名"`
	}{
		{name: "node kind", kind: "node", key: "some-key"},
		{name: "edge kind", kind: "edge", key: "another-key"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id := generatedGraphID(tc.kind, tc.key)
			require.Contains(t, id, tc.kind+":")
			// kind + ":" + 12 bytes hex = 24 chars
			// 类型后接冒号及 12 字节对应的 24 个十六进制字符。
			require.Len(t, id, len(tc.kind)+1+24)
		})
	}

	t.Run("deterministic for same input", func(t *testing.T) {
		id1 := generatedGraphID("node", "same-key")
		id2 := generatedGraphID("node", "same-key")
		require.Equal(t, id1, id2)
	})

	t.Run("different input produces different output", func(t *testing.T) {
		id1 := generatedGraphID("node", "key-a")
		id2 := generatedGraphID("node", "key-b")
		require.NotEqual(t, id1, id2)
	})
}

func TestRepoGraphEdgeKey(t *testing.T) {
	got := repoGraphEdgeKey("from-node", "calls", "to-node")
	require.Equal(t, "from-node::calls::to-node", got)
}

func TestGraphNodeFromCodeAST(t *testing.T) {
	tests := []struct {
		name         string         `desc:"测试用例名称"`
		astNode      *codeast.Node  `desc:"语法树节点"`
		nodeID       string         `desc:"节点标识"`
		relPath      string         `desc:"相对路径"`
		baseMetadata map[string]any `desc:"基础元数据"`
	}{
		{
			name: "basic fields mapped correctly",
			astNode: &codeast.Node{
				ID:        "pkg.MyFunc",
				Name:      "MyFunc",
				FullName:  "pkg.MyFunc",
				Type:      codeast.EntityFunction,
				Code:      "func MyFunc() {}",
				Language:  codeast.LanguageGo,
				Scope:     codeast.ScopeCode,
				FilePath:  "/repo/pkg/myfunc.go",
				LineStart: 10,
				LineEnd:   12,
				Signature: "func MyFunc()",
				Package:   "pkg",
				Comment:   "MyFunc does something.",
			},
			nodeID:  "node:abc123",
			relPath: "pkg/myfunc.go",
			baseMetadata: map[string]any{
				"source": "repo",
			},
		},
		{
			name: "nil base metadata still creates metadata map",
			astNode: &codeast.Node{
				ID:       "pkg.Simple",
				Name:     "Simple",
				FullName: "pkg.Simple",
				Type:     codeast.EntityFunction,
				Code:     "func Simple() {}",
				Language: codeast.LanguageGo,
				Scope:    codeast.ScopeCode,
			},
			nodeID:       "node:def456",
			relPath:      "pkg/simple.go",
			baseMetadata: nil,
		},
		{
			name: "empty package and comment are excluded",
			astNode: &codeast.Node{
				ID:       "pkg.NoExtra",
				Name:     "NoExtra",
				FullName: "pkg.NoExtra",
				Type:     codeast.EntityFunction,
				Code:     "func NoExtra() {}",
				Language: codeast.LanguageGo,
				Scope:    codeast.ScopeCode,
				Package:  "",
				Comment:  "",
			},
			nodeID:       "node:ghi789",
			relPath:      "pkg/noextra.go",
			baseMetadata: map[string]any{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			node := graphNodeFromCodeAST(tc.astNode, tc.nodeID, tc.relPath, tc.baseMetadata)

			require.Equal(t, tc.nodeID, node.ID)
			require.Equal(t, tc.astNode.Name, node.Name)
			require.Equal(t, tc.astNode.Code, node.Content)
			require.NotNil(t, node.Metadata)

			require.Equal(t, string(tc.astNode.Type), node.Metadata[codeast.TrpcAstMetaPrefix+"type"])
			require.Equal(t, tc.astNode.Name, node.Metadata[codeast.TrpcAstMetaPrefix+"name"])
			require.Equal(t, tc.astNode.FullName, node.Metadata[codeast.TrpcAstMetaPrefix+"full_name"])
			require.Equal(t, string(tc.astNode.Language), node.Metadata[codeast.TrpcAstMetaPrefix+"language"])
			require.Equal(t, string(tc.astNode.Scope), node.Metadata[codeast.TrpcAstMetaPrefix+"scope"])
			require.Equal(t, tc.relPath, node.Metadata[codeast.TrpcAstMetaPrefix+"file_path"])
			require.Equal(t, tc.astNode.LineStart, node.Metadata[codeast.TrpcAstMetaPrefix+"line_start"])
			require.Equal(t, tc.astNode.LineEnd, node.Metadata[codeast.TrpcAstMetaPrefix+"line_end"])
			require.Equal(t, tc.astNode.Signature, node.Metadata[codeast.TrpcAstMetaPrefix+"signature"])
			require.Equal(t, tc.relPath, node.Metadata[source.MetaFilePath])
			require.Equal(t, tc.astNode.ChunkIndex, node.Metadata[source.MetaChunkIndex])
			require.Equal(t, len([]rune(tc.astNode.Code)), node.Metadata[source.MetaContentLength])

			if tc.astNode.Package != "" {
				require.Equal(t, tc.astNode.Package, node.Metadata[codeast.TrpcAstMetaPrefix+"package"])
			} else {
				require.NotContains(t, node.Metadata, codeast.TrpcAstMetaPrefix+"package")
			}
			if tc.astNode.Comment != "" {
				require.Equal(t, tc.astNode.Comment, node.Metadata[codeast.TrpcAstMetaPrefix+"comment"])
			} else {
				require.NotContains(t, node.Metadata, codeast.TrpcAstMetaPrefix+"comment")
			}

			require.NotContains(t, node.Metadata, source.MetaRepoURL)
			require.NotContains(t, node.Metadata, source.MetaRepoPath)
			require.NotContains(t, node.Metadata, codeast.TrpcAstMetaPrefix+"go_type_kind")
		})
	}

	t.Run("ast node metadata is merged with prefix", func(t *testing.T) {
		astNode := &codeast.Node{
			ID:       "pkg.WithMeta",
			Name:     "WithMeta",
			FullName: "pkg.WithMeta",
			Type:     codeast.EntityFunction,
			Code:     "func WithMeta() {}",
			Language: codeast.LanguageGo,
			Scope:    codeast.ScopeCode,
			Metadata: map[string]any{"receiver_type": "Service"},
		}
		node := graphNodeFromCodeAST(astNode, "node:meta", "pkg/withmeta.go", nil)
		require.Equal(t, "Service", node.Metadata[codeast.TrpcAstMetaPrefix+"receiver_type"])
	})

	t.Run("base metadata repo keys are deleted", func(t *testing.T) {
		astNode := &codeast.Node{
			ID: "pkg.Del", Name: "Del", FullName: "pkg.Del",
			Type: codeast.EntityFunction, Code: "func Del() {}",
			Language: codeast.LanguageGo, Scope: codeast.ScopeCode,
		}
		base := map[string]any{
			source.MetaRepoURL:  "https://example.com/repo",
			source.MetaRepoPath: "/tmp/repo",
		}
		node := graphNodeFromCodeAST(astNode, "node:del", "pkg/del.go", base)
		require.NotContains(t, node.Metadata, source.MetaRepoURL)
		require.NotContains(t, node.Metadata, source.MetaRepoPath)
	})
}

func TestGraphNodeFromDocumentChunk(t *testing.T) {
	tests := []struct {
		name         string             `desc:"测试用例名称"`
		doc          *document.Document `desc:"文档"`
		nodeID       string             `desc:"节点标识"`
		relPath      string             `desc:"相对路径"`
		chunkIndex   int                `desc:"分块索引"`
		baseMetadata map[string]any     `desc:"基础元数据"`
		wantName     string             `desc:"预期名称"`
	}{
		{
			name: "basic mapping",
			doc: &document.Document{
				Name:    "README.md",
				Content: "# Hello World",
			},
			nodeID:       "node:doc1",
			relPath:      "README.md",
			chunkIndex:   0,
			baseMetadata: map[string]any{"source": "repo"},
			wantName:     "README.md",
		},
		{
			name: "empty doc name uses relPath",
			doc: &document.Document{
				Name:    "",
				Content: "some content",
			},
			nodeID:       "node:doc2",
			relPath:      "docs/guide.md",
			chunkIndex:   1,
			baseMetadata: nil,
			wantName:     "docs/guide.md",
		},
		{
			name: "doc metadata is merged excluding repo keys",
			doc: &document.Document{
				Name:    "notes.md",
				Content: "notes",
				Metadata: map[string]any{
					"custom_key":       "custom_value",
					source.MetaRepoURL: "should-be-excluded",
				},
			},
			nodeID:       "node:doc3",
			relPath:      "notes.md",
			chunkIndex:   0,
			baseMetadata: map[string]any{},
			wantName:     "notes.md",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			node := graphNodeFromDocumentChunk(tc.doc, tc.nodeID, tc.relPath, tc.chunkIndex, tc.baseMetadata)

			require.Equal(t, tc.nodeID, node.ID)
			require.Equal(t, tc.wantName, node.Name)
			require.Equal(t, tc.doc.Content, node.Content)
			require.NotNil(t, node.Metadata)
			require.Equal(t, tc.relPath, node.Metadata[source.MetaFilePath])
			require.Equal(t, tc.chunkIndex, node.Metadata[source.MetaChunkIndex])
			require.Equal(t, len([]rune(tc.doc.Content)), node.Metadata[source.MetaContentLength])
		})
	}

	t.Run("repo url and repo path keys from doc metadata are excluded", func(t *testing.T) {
		doc := &document.Document{
			Name:    "test.md",
			Content: "test",
			Metadata: map[string]any{
				source.MetaRepoURL:  "https://example.com",
				source.MetaRepoPath: "/tmp/repo",
				"keep":              "this",
			},
		}
		node := graphNodeFromDocumentChunk(doc, "node:x", "test.md", 0, nil)
		require.NotContains(t, node.Metadata, source.MetaRepoURL)
		require.NotContains(t, node.Metadata, source.MetaRepoPath)
		require.Equal(t, "this", node.Metadata["keep"])
	})

	t.Run("nil doc metadata does not panic", func(t *testing.T) {
		doc := &document.Document{
			Name:    "safe.md",
			Content: "safe",
		}
		node := graphNodeFromDocumentChunk(doc, "node:safe", "safe.md", 0, map[string]any{"base": true})
		require.Equal(t, true, node.Metadata["base"])
	})

	t.Run("base metadata is cloned not shared", func(t *testing.T) {
		base := map[string]any{"shared": "original"}
		doc := &document.Document{Name: "a.md", Content: "a"}
		node := graphNodeFromDocumentChunk(doc, "node:clone", "a.md", 0, base)
		node.Metadata["shared"] = "modified"
		require.Equal(t, "original", base["shared"])
	})
}

func TestGraphNodeFromCodeASTUnicodeContent(t *testing.T) {
	astNode := &codeast.Node{
		ID: "pkg.Unicode", Name: "Unicode", FullName: "pkg.Unicode",
		Type: codeast.EntityFunction, Code: "func Unicode() string { return \"你好世界\" }",
		Language: codeast.LanguageGo, Scope: codeast.ScopeCode,
	}
	node := graphNodeFromCodeAST(astNode, "node:unicode", "pkg/unicode.go", nil)
	require.Equal(t, len([]rune(astNode.Code)), node.Metadata[source.MetaContentLength])
	require.NotEqual(t, len(astNode.Code), node.Metadata[source.MetaContentLength])
}

func TestGraphNodeFromDocumentChunkUnicodeContent(t *testing.T) {
	doc := &document.Document{
		Name:    "notes.md",
		Content: "你好世界 Hello World",
	}
	node := graphNodeFromDocumentChunk(doc, "node:udc", "notes.md", 0, nil)
	require.Equal(t, len([]rune(doc.Content)), node.Metadata[source.MetaContentLength])
}

func TestGraphDataFromCodeASTSelfReferentialEdge(t *testing.T) {
	dir := t.TempDir()

	result := &codeast.Result{
		Nodes: []*codeast.Node{
			{
				ID: "pkg.Recursive", Type: codeast.EntityFunction,
				Name: "Recursive", FullName: "pkg.Recursive",
				Language: codeast.LanguageGo, Scope: codeast.ScopeCode,
				Code:      "func Recursive() { Recursive() }",
				FilePath:  filepath.Join(dir, "service.go"),
				LineStart: 1, LineEnd: 1,
			},
		},
		Edges: []*codeast.Edge{
			{FromID: "pkg.Recursive", ToID: "pkg.Recursive", Type: codeast.RelationCalls},
		},
	}
	allowed := map[string]struct{}{"service.go": {}}
	data := graphDataFromCodeAST(result, dir, &repoInfo{name: "demo"}, allowed)
	require.Len(t, data.Nodes, 1)
	require.Len(t, data.Edges, 1)
	require.Equal(t, data.Edges[0].FromID, data.Edges[0].ToID)
}

func TestGraphDataFromCodeASTEdgeNilMetadata(t *testing.T) {
	dir := t.TempDir()

	result := &codeast.Result{
		Nodes: []*codeast.Node{
			{
				ID: "pkg.A", Type: codeast.EntityFunction,
				Name: "A", FullName: "pkg.A",
				Language: codeast.LanguageGo, Scope: codeast.ScopeCode,
				Code: "func A() {}", FilePath: filepath.Join(dir, "service.go"),
				LineStart: 1, LineEnd: 1,
			},
			{
				ID: "pkg.B", Type: codeast.EntityFunction,
				Name: "B", FullName: "pkg.B",
				Language: codeast.LanguageGo, Scope: codeast.ScopeCode,
				Code: "func B() {}", FilePath: filepath.Join(dir, "service.go"),
				LineStart: 2, LineEnd: 2,
			},
		},
		Edges: []*codeast.Edge{
			{FromID: "pkg.A", ToID: "pkg.B", Type: codeast.RelationCalls, Metadata: nil},
		},
	}
	allowed := map[string]struct{}{"service.go": {}}
	data := graphDataFromCodeAST(result, dir, &repoInfo{name: "demo"}, allowed)
	require.Len(t, data.Edges, 1)
	require.NotNil(t, data.Edges[0].Metadata)
	require.Equal(t, "repo_graph_source", data.Edges[0].Metadata["builder"])
}

func TestGraphDataFromCodeASTEmptyAllowedPaths(t *testing.T) {
	dir := t.TempDir()
	result := &codeast.Result{
		Nodes: []*codeast.Node{
			{
				ID: "pkg.Func", Type: codeast.EntityFunction,
				Name: "Func", FullName: "pkg.Func",
				Language: codeast.LanguageGo, Scope: codeast.ScopeCode,
				Code: "func Func() {}", FilePath: filepath.Join(dir, "service.go"),
				LineStart: 1, LineEnd: 1,
			},
		},
		Edges: []*codeast.Edge{
			{FromID: "pkg.Func", ToID: "pkg.Func", Type: codeast.RelationCalls},
		},
	}
	data := graphDataFromCodeAST(result, dir, &repoInfo{name: "demo"}, map[string]struct{}{})
	require.Empty(t, data.Nodes)
	require.Empty(t, data.Edges)
}

func TestGraphDataFromCodeASTFuzzySymbolResolution(t *testing.T) {
	dir := t.TempDir()

	result := &codeast.Result{
		Nodes: []*codeast.Node{
			{
				ID: "pkg.agents._base_agent.BaseAgent", Type: codeast.EntityClass,
				Name: "BaseAgent", FullName: "pkg.agents._base_agent.BaseAgent",
				Language: codeast.LanguagePython, Scope: codeast.ScopeCode,
				Code: "class BaseAgent(AgentABC): ...", FilePath: filepath.Join(dir, "agent.py"),
				LineStart: 1, LineEnd: 1,
			},
			{
				ID: "pkg.abc._agent.AgentABC", Type: codeast.EntityClass,
				Name: "AgentABC", FullName: "pkg.abc._agent.AgentABC",
				Language: codeast.LanguagePython, Scope: codeast.ScopeCode,
				Code: "class AgentABC: ...", FilePath: filepath.Join(dir, "abc.py"),
				LineStart: 1, LineEnd: 1,
			},
		},
		Edges: []*codeast.Edge{
			// Edge uses the re-export path (missing internal module segment)
			// 边使用省略内部模块的重新导出路径。
			{FromID: "pkg.agents._base_agent.BaseAgent", ToID: "pkg.abc.AgentABC", Type: codeast.RelationInherits},
		},
	}
	allowed := map[string]struct{}{"agent.py": {}, "abc.py": {}}
	data := graphDataFromCodeAST(result, dir, &repoInfo{name: "demo"}, allowed)
	require.Len(t, data.Nodes, 2)
	require.Len(t, data.Edges, 1, "INHERITS edge should be resolved via prefix matching")
	require.Equal(t, string(codeast.RelationInherits), data.Edges[0].Type)
}

func TestGraphDataFromCodeASTResolvesPythonSameModuleBareTarget(t *testing.T) {
	dir := t.TempDir()

	result := &codeast.Result{
		Nodes: []*codeast.Node{
			{
				ID: "sample.BaseHandler", Type: codeast.EntityClass,
				Name: "BaseHandler", FullName: "sample.BaseHandler",
				Language: codeast.LanguagePython, Scope: codeast.ScopeCode,
				Code: "class BaseHandler: pass", FilePath: filepath.Join(dir, "sample.py"),
				LineStart: 1, LineEnd: 1,
			},
			{
				ID: "sample.HTTPHandler", Type: codeast.EntityClass,
				Name: "HTTPHandler", FullName: "sample.HTTPHandler",
				Language: codeast.LanguagePython, Scope: codeast.ScopeCode,
				Code: "class HTTPHandler(BaseHandler): pass", FilePath: filepath.Join(dir, "sample.py"),
				LineStart: 2, LineEnd: 2,
			},
		},
		Edges: []*codeast.Edge{
			{FromID: "sample.HTTPHandler", ToID: "BaseHandler", Type: codeast.RelationInherits},
		},
	}
	allowed := map[string]struct{}{"sample.py": {}}
	data := graphDataFromCodeAST(result, dir, &repoInfo{name: "demo"}, allowed)
	require.Len(t, data.Nodes, 2)
	require.Len(t, data.Edges, 1, "same-module bare Python target should resolve relative to the source symbol")
	require.Equal(t, string(codeast.RelationInherits), data.Edges[0].Type)
}

func TestResolveTargetSymbolIDBareNameAmbiguous(t *testing.T) {
	kept := map[string]struct{}{
		"pkg.a.Source":         {},
		"pkg.a.internal.Model": {},
		"pkg.a.other.Model":    {},
	}
	idx := buildShortNameIndex(kept)
	require.Equal(t, "", resolveTargetSymbolID("Model", "pkg.a.Source", kept, idx))
}

func TestResolveSymbolIDExactMatch(t *testing.T) {
	kept := map[string]struct{}{"pkg.foo.Bar": {}}
	idx := buildShortNameIndex(kept)
	require.Equal(t, "pkg.foo.Bar", resolveSymbolID("pkg.foo.Bar", kept, idx))
}

func TestResolveSymbolIDShortNameUnique(t *testing.T) {
	kept := map[string]struct{}{"pkg.internal.UniqueClass": {}}
	idx := buildShortNameIndex(kept)
	// "pkg.UniqueClass" has prefix "pkg" which IS a prefix of "pkg.internal" — valid re-export match.
	// 包前缀 pkg 匹配 pkg.internal，允许重新导出。
	require.Equal(t, "pkg.internal.UniqueClass", resolveSymbolID("pkg.UniqueClass", kept, idx))
	// "some.UniqueClass" has prefix "some" which is NOT a prefix of "pkg.internal" — rejected.
	// 前缀 some 不匹配 pkg.internal，拒绝匹配。
	require.Equal(t, "", resolveSymbolID("some.UniqueClass", kept, idx))
}

func TestResolveSymbolIDBareShortNameRejected(t *testing.T) {
	kept := map[string]struct{}{"pkg.internal.UniqueClass": {}}
	idx := buildShortNameIndex(kept)
	// Bare short name (no dot) must not resolve — no path context to anchor the match.
	// 只有短名称时缺少路径上下文，不应解析。
	require.Equal(t, "", resolveSymbolID("UniqueClass", kept, idx))
}

func TestResolveSymbolIDPrefixMatch(t *testing.T) {
	kept := map[string]struct{}{
		"pkg.abc._agent.AgentABC":     {},
		"pkg.models._types.AgentType": {},
	}
	idx := buildShortNameIndex(kept)
	// "pkg.abc.AgentABC" should match "pkg.abc._agent.AgentABC" via prefix
	// 按包前缀匹配省略内部模块的符号。
	require.Equal(t, "pkg.abc._agent.AgentABC", resolveSymbolID("pkg.abc.AgentABC", kept, idx))
}

func TestResolveSymbolIDAmbiguous(t *testing.T) {
	kept := map[string]struct{}{
		"pkg.a.run": {},
		"pkg.b.run": {},
	}
	idx := buildShortNameIndex(kept)
	// "other.run" has path context but prefix "other" matches neither "pkg.a" nor "pkg.b".
	// 虽然提供了路径，但 other 与两个候选包均不匹配。
	require.Equal(t, "", resolveSymbolID("other.run", kept, idx))
}

func TestRepoGraphNamespaceCommitTargetKind(t *testing.T) {
	info := &repoInfo{
		name:       "demo",
		branch:     "abc123",
		targetKind: "commit",
	}
	got := repoGraphNamespace(info)
	require.Equal(t, "repo:demo#commit:abc123", got)
}
