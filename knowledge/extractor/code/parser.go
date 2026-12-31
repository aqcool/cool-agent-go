// Package code parses repository snapshots into searchable symbols and relationships.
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
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/codeast"
)

// Parser consumes tar snapshots from repo.Handler. Register the corresponding
// language readers in the consumer. Only parse trusted repositories.
type Parser struct {
	// Concurrency sets directory parser parallelism. Zero uses the parser default.
	Concurrency int
}

// SupportedFormats reports the snapshot extension.
func (Parser) SupportedFormats() []string { return []string{".tar"} }

// Parse reconstructs selected regular files in an isolated directory so that
// cross-file references can be resolved. The caller bounds the input size.
func (p Parser) Parse(ctx context.Context, in extractor.Input) (out *extractor.Document, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Reader == nil {
		return nil, errors.New("missing snapshot reader")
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
		ext := filepath.Ext(name)
		if ext == ".go" || ext == ".py" || ext == ".mod" {
			continue
		}
		r, ok := reader.GetReader(ext, reader.WithChunk(false))
		if !ok {
			continue
		}
		docs, err := r.ReadFromFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		for i, doc := range docs {
			if doc == nil {
				return nil, errors.New("reader returned a nil document")
			}
			key := repoGraphNodeKey(repoGraphNamespace(info), "document", fmt.Sprintf("%s:%d", name, i))
			node := graphNodeFromDocumentChunk(doc, generatedGraphID("node", key), name, i, baseMetadata(info))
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
		parser, ok := codeast.GetDirectoryParser(lang.fileType)
		if !ok {
			return fmt.Errorf("missing directory parser for %s", lang.fileType)
		}
		result, err := parser.ParseDirectory(root, codeast.WithParseConcurrency(p.Concurrency), codeast.WithParseIncludeFiles(absoluteAllowedPaths(root, allowed)))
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
