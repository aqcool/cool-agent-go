// Package code parses source files and repository snapshots into searchable symbols and relationships.
package code

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code/internal/golang"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code/internal/proto"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code/internal/python"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
)

// Parser extracts Go, Python and Protobuf symbols. Only parse trusted repositories.
type Parser struct {
	// Documents optionally handles non-code files in repository snapshots.
	Documents extractor.Parser `desc:"仓库文档解析器"`
	// Concurrency sets directory parser parallelism. Zero uses the parser default.
	Concurrency int
}

// SupportedFormats lists source files and the tar snapshots produced by repo.Handler.
func (Parser) SupportedFormats() []string { return []string{".go", ".py", ".proto", ".tar"} }

// Parse reads one file or reconstructs a snapshot in an isolated directory so that
// cross-file references can be resolved. The caller bounds the input size.
func (p Parser) Parse(ctx context.Context, in extractor.Input) (out *extractor.Document, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Reader == nil {
		return nil, errors.New("missing code input")
	}
	if ext := strings.ToLower(filepath.Ext(in.Filename)); ext != "" && ext != ".tar" {
		return parseFile(ctx, in, ext)
	}
	root, err := os.MkdirTemp("", "knowledge-code-*")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	files, info, err := unpack(ctx, in.Reader, root)
	if err != nil {
		return nil, err
	}
	data := &graph.Data{}
	if err := p.parseSymbols(ctx, root, files, info, data); err != nil {
		return nil, err
	}
	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".go" || ext == ".py" || ext == ".mod" {
			continue
		}
		parser := p.Documents
		if ext == ".proto" {
			parser = p
		}
		if parser == nil || !extractor.Supports(parser, ext) {
			continue
		}
		f, err := os.Open(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		doc, err := parser.Parse(ctx, extractor.Input{Filename: name, Reader: f})
		if err = errors.Join(err, f.Close()); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if doc == nil {
			return nil, errors.New("parser returned a nil document")
		}
		for i, b := range doc.Blocks {
			content := b.Content()
			if strings.TrimSpace(content) == "" {
				continue
			}
			key := repoGraphNodeKey(repoGraphNamespace(info), "document", fmt.Sprintf("%s:%d", name, i))
			symbol, _ := b.Metadata[codeast.TrpcAstMetaPrefix+"name"].(string)
			part := &document.Document{Name: symbol, Content: content, Metadata: b.Metadata}
			node := graphNodeFromDocumentChunk(part, generatedGraphID("node", key), name, i, baseMetadata(info))
			data.Nodes = append(data.Nodes, node)
		}
	}
	sort.Slice(data.Nodes, func(i, j int) bool { return data.Nodes[i].ID < data.Nodes[j].ID })
	out = &extractor.Document{Graph: data}
	for _, n := range data.Nodes {
		block := extractor.Block{ID: n.ID, Type: extractor.BlockText, Text: n.Content, Metadata: n.Metadata}
		if n.Metadata[codeast.TrpcAstMetaPrefix+"language"] != nil {
			block.Type = extractor.BlockCode
			var fields []string
			for _, key := range []string{"full_name", "signature", "comment"} {
				if value, ok := n.Metadata[codeast.TrpcAstMetaPrefix+key].(string); ok && value != "" {
					fields = append(fields, value)
				}
			}
			block.EmbeddingText = strings.Join(fields, "\n")
		}
		out.Blocks = append(out.Blocks, block)
	}
	return out, ctx.Err()
}

func parseFile(ctx context.Context, in extractor.Input, ext string) (*extractor.Document, error) {
	var parse func(string, string) (*codeast.Result, error)
	var opts codeast.NodeDocumentPayloadOptions
	switch ext {
	case ".go":
		parse = golang.NewParser().ParseContent
		opts.BuildEmbeddingText = golang.BuildNodeEmbeddingText
	case ".py":
		parse = python.NewParser().ParseContent
		opts.BuildEmbeddingText = python.BuildNodeEmbeddingText
	case ".proto":
		parse = proto.NewParser().ParseContent
		opts.BuildEmbeddingText = proto.BuildNodeEmbeddingText
		opts.FormatType = func(t codeast.EntityType) string { return strings.ToLower(string(t)) }
	default:
		return nil, fmt.Errorf("unsupported code format %q", ext)
	}
	raw, err := io.ReadAll(in.Reader)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	content := string(raw)
	result, err := parse(in.Filename, content)
	if err != nil {
		return nil, err
	}
	opts.FileInfo = result.File
	doc := &extractor.Document{}
	for i, node := range codeast.NodesToDocumentPayloads(result, opts) {
		doc.Blocks = append(doc.Blocks, extractor.Block{ID: strconv.Itoa(i + 1), Type: extractor.BlockCode, Text: node.Content, EmbeddingText: node.EmbeddingText, Metadata: node.Metadata})
	}
	if len(doc.Blocks) == 0 {
		doc.Blocks = []extractor.Block{{ID: "1", Type: extractor.BlockCode, Text: content}}
	}
	return doc, ctx.Err()
}

func (p Parser) parseSymbols(ctx context.Context, root string, files []string, info *repoInfo, data *graph.Data) error {
	for _, lang := range supportedCodeLanguages {
		allowed := make(map[string]struct{})
		for _, name := range files {
			base := filepath.Base(name)
			if filepath.Ext(name) != lang.ext || (lang.skipPrefix != "" && strings.HasPrefix(base, lang.skipPrefix)) ||
				(lang.skipSuffix != "" && strings.HasSuffix(base, lang.skipSuffix)) || slices.Contains(lang.skipNames, base) {
				continue
			}
			allowed[name] = struct{}{}
		}
		if len(allowed) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := lang.parser.ParseDirectory(root, codeast.WithParseConcurrency(p.Concurrency), codeast.WithParseIncludeFiles(absoluteAllowedPaths(root, allowed)))
		if err != nil {
			return err
		}
		g := graphDataFromCodeAST(result, root, info, allowed)
		data.Nodes = append(data.Nodes, g.Nodes...)
		data.Edges = append(data.Edges, g.Edges...)
	}
	return ctx.Err()
}

func unpack(ctx context.Context, r io.Reader, root string) ([]string, *repoInfo, error) {
	var files []string
	info := &repoInfo{}
	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		h, err := tr.Next()
		if err == io.EOF {
			return files, info, nil
		}
		if err != nil {
			return nil, nil, err
		}
		if h.Typeflag != tar.TypeReg || !fs.ValidPath(h.Name) || !filepath.IsLocal(h.Name) || strings.Contains(h.Name, "\\") || h.Name == "." {
			return nil, nil, errors.New("invalid repository snapshot entry")
		}
		if len(files) == 0 {
			info.name = h.PAXRecords["repo.name"]
			info.branch = h.PAXRecords["repo.target"]
			info.targetKind = h.PAXRecords["repo.kind"]
			if info.name == "" {
				return nil, nil, errors.New("missing repository name")
			}
		}
		path := filepath.Join(root, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, nil, err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, nil, err
		}
		_, err = io.CopyN(f, tr, h.Size)
		if err = errors.Join(err, f.Close()); err != nil {
			return nil, nil, err
		}
		files = append(files, h.Name)
	}
}
