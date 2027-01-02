package code_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/repo"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func writeGoModuleFiles(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"go.mod": "module example.com/demo\n\ngo 1.21\n",
		"service.go": `package demo

import "context"

type Service struct{}

func NewService() *Service {
	return &Service{}
}

func (s *Service) Do(ctx context.Context) error {
	return nil
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
}

func TestRepositorySnapshotResolvesCallsAcrossFiles(t *testing.T) {
	root := t.TempDir()
	writeGoModuleFiles(t, root)
	if err := os.WriteFile(filepath.Join(root, "client.go"), []byte("package demo\nfunc Client() *Service { return NewService() }"), 0600); err != nil {
		t.Fatal(err)
	}
	var snapshot bytes.Buffer
	h := repo.Handler{
		Snapshot:  true,
		Authorize: func(context.Context, store.Scope, repo.Repository) error { return nil },
		Save: func(_ context.Context, _ store.Scope, _ source.FileInfo, r io.Reader) (string, string, error) {
			_, err := snapshot.ReadFrom(r)
			return "db://repo", "", err
		},
		Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "code", nil },
	}
	ctx := context.Background()
	input := repo.Input{Repository: repo.Repository{Dir: root, RepoName: "demo"}, FileExtensions: []string{".go", ".mod"}}
	count := 0
	err := h.Read(ctx, store.Scope{}, input, func(m source.Material) error {
		count++
		layout, err := (code.Parser{}).Parse(ctx, extractor.Input{Reader: &snapshot})
		if err != nil {
			return err
		}
		if m.Parser != "code" || m.Item.Title != "demo" || len(layout.Blocks) == 0 || layout.Graph == nil {
			t.Fatal("expected one snapshot with searchable graph data")
		}
		names := map[string]string{}
		for _, b := range layout.Blocks {
			if b.Metadata[source.MetaRepoName] != "demo" {
				t.Fatalf("missing repository metadata on %s", b.ID)
			}
			names[b.ID], _ = b.Metadata["trpc_ast_full_name"].(string)
			if names[b.ID] == "example.com/demo.Client" && !strings.Contains(b.EmbeddingText, names[b.ID]) {
				t.Fatal("missing symbol in embedding text")
			}
		}
		for _, e := range layout.Graph.Edges {
			if names[e.FromID] == "example.com/demo.Client" && names[e.ToID] == "example.com/demo.NewService" {
				return nil
			}
		}
		t.Fatalf("missing cross-file call among %v", names)
		return nil
	})
	if err != nil || count != 1 {
		t.Fatalf("delivered %d snapshots, error %v", count, err)
	}
}
