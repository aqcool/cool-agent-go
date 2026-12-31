// Package ingest runs the examples against an isolated Asynq queue and a new
// knowledge base in a migrated PostgreSQL database. Use dedicated demo services.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/markdown"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/proto"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/text"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/auto"
	"github.com/aqcool/cool-agent-go/knowledge/source/dir"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/source/repo"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	web "github.com/aqcool/cool-agent-go/knowledge/source/url"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	pg "github.com/aqcool/cool-agent-go/knowledge/store/postgres"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	queue "github.com/aqcool/cool-agent-go/knowledge/worker/asynq"
	"github.com/hibiken/asynq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Input pairs an exact source key with the arguments for one Add.
type Input struct {
	Key   string
	Value any
}

// Config contains trusted demo inputs and optional consumer settings.
type Config struct {
	Inputs  []Input
	Root    string
	Parser  extractor.Parser
	Inspect func(context.Context, store.Store, store.Scope) error
}

// Run starts a consumer, submits the inputs and waits before the example queries
// its vector store. The returned search instance does not own the queue or SQL pool.
func Run(ctx context.Context, cfg Config, opts ...knowledge.Option) (*knowledge.BuiltinKnowledge, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	dsn := os.Getenv("KNOWLEDGE_POSTGRES_DSN")
	if dsn == "" {
		return nil, errors.New("set KNOWLEDGE_POSTGRES_DSN to a migrated demo database")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	records, err := pg.New(db)
	if err != nil {
		return nil, err
	}
	var schema store.MetadataSchema
	for _, key := range []string{"topic", "category", "difficulty", "content_type", "source_type", "format", "chunking"} {
		schema = append(schema, store.FieldDefinition{Key: key, Name: key, Type: store.FieldTypeString, Filterable: true})
	}
	base, err := records.CreateKnowledge(ctx, 0, store.KnowledgeSpec{Name: "example", MetadataSchema: schema})
	if err != nil {
		return nil, err
	}
	scope := base.Scope
	addr := os.Getenv("KNOWLEDGE_REDIS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6379"
	}
	conn := asynq.RedisClientOpt{Addr: addr}
	client := asynq.NewClient(conn)
	defer client.Close()
	name := fmt.Sprintf("knowledge-%d", scope.KnowledgeID)
	server := asynq.NewServer(conn, asynq.Config{
		Concurrency: 1, Queues: map[string]int{name: 1},
		BaseContext: func() context.Context { return ctx }, TaskCheckInterval: 100 * time.Millisecond,
	})
	bindings, err := cfg.bindings(scope)
	if err != nil {
		return nil, err
	}
	submitter := queue.New(client, asynq.Queue(name), asynq.Timeout(30*time.Minute))
	settings := append(bindings, knowledge.WithKnowStore(records), knowledge.WithWorker(submitter))
	kb := knowledge.New(append(settings, opts...)...)
	done := make(chan error, 1)
	mux := asynq.NewServeMux()
	mux.Handle(queue.SourceTaskName, queue.NewHandler(func(ctx context.Context, t worker.Task) error {
		if t.Scope != scope {
			return store.ErrNotFound
		}
		err := kb.HandleTask(ctx, t)
		select {
		case done <- err:
		default:
		}
		return err
	}))
	if err := server.Start(mux); err != nil {
		return nil, err
	}
	defer server.Shutdown()
	for _, input := range cfg.Inputs {
		id, err := kb.Add(ctx, scope, input.Key, input.Value)
		if err != nil {
			return nil, err
		}
		fmt.Printf("Submitted %s task %s\n", input.Key, id)
		select {
		case err := <-done:
			if err != nil {
				return nil, err
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if cfg.Inspect != nil {
		if err := cfg.Inspect(ctx, records, scope); err != nil {
			return nil, err
		}
	}
	return knowledge.New(opts...), nil
}

const maxBytes = 256 << 20

func (cfg Config) bindings(scope store.Scope) ([]knowledge.Option, error) {
	var files sync.Map
	repos := make(map[repo.Repository]bool)
	for _, in := range cfg.Inputs {
		switch v := in.Value.(type) {
		case file.Input:
			files.Store(v.URI, source.FileInfo{Filename: filepath.Base(v.URI)})
		case repo.Input:
			repos[v.Repository] = true
		}
	}
	root := os.Getenv("KNOWLEDGE_DATA_DIR")
	if root == "" {
		root = filepath.Join(os.TempDir(), "knowledge-originals")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	path, err := os.MkdirTemp(root, "demo-*")
	if err != nil {
		return nil, err
	}
	save := func(_ context.Context, s store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
		if scope != s {
			return "", "", store.ErrNotFound
		}
		f, err := os.CreateTemp(path, "*"+filepath.Ext(info.Filename))
		if err != nil {
			return "", "", err
		}
		n, err := io.Copy(f, io.LimitReader(r, maxBytes+1))
		err = errors.Join(err, f.Close())
		if err == nil && (n == 0 || n > maxBytes || (info.Size > 0 && info.Size != n)) {
			err = errors.New("invalid original size")
		}
		if err != nil {
			return "", "", errors.Join(err, os.Remove(f.Name()))
		}
		info.Size = n
		files.Store(f.Name(), info)
		return f.Name(), "", nil
	}
	resolve := func(_ context.Context, s store.Scope, uri string) (source.FileInfo, string, error) {
		saved, ok := files.Load(uri)
		if scope != s || !ok {
			return source.FileInfo{}, "", store.ErrNotFound
		}
		stat, err := os.Stat(uri)
		if err != nil {
			return source.FileInfo{}, "", err
		}
		info := saved.(source.FileInfo)
		if !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > maxBytes || (info.Size > 0 && info.Size != stat.Size()) {
			return source.FileInfo{}, "", errors.New("invalid file")
		}
		info.Size = stat.Size()
		return info, "", nil
	}
	open := func(ctx context.Context, s store.Scope, uri string) (extractor.Input, error) {
		info, _, err := resolve(ctx, s, uri)
		if err != nil {
			return extractor.Input{}, err
		}
		f, err := os.Open(uri)
		return extractor.Input{Filename: info.Filename, ContentType: info.ContentType, Size: info.Size, Reader: f}, err
	}
	var parsers []knowledge.ParserBinding
	for _, ext := range reader.GetRegisteredExtensions() {
		r, ok := reader.GetReader(ext)
		if ok {
			parsers = append(parsers, knowledge.ParserBinding{Key: ext, Parser: reader.Parser{Reader: r}})
		}
	}
	parsers = append(parsers, knowledge.ParserBinding{Key: "snapshot", Parser: code.Parser{}})
	if cfg.Parser != nil {
		parsers = append(parsers, knowledge.ParserBinding{Key: "custom", Parser: cfg.Parser})
	}
	choose := func(_ context.Context, _ store.Scope, f source.FileInfo) (string, error) {
		if cfg.Parser != nil {
			return "custom", nil
		}
		ext := strings.ToLower(filepath.Ext(f.Filename))
		if ext == ".html" {
			return ".txt", nil
		}
		return ext, nil
	}
	rootFS := func(_ context.Context, s store.Scope) (fs.FS, error) {
		if s != scope || cfg.Root == "" {
			return nil, store.ErrNotFound
		}
		return os.DirFS(cfg.Root), nil
	}
	handlers := []knowledge.SourceBinding{
		knowledge.BindSource("file", file.Handler{Resolve: resolve, Select: choose}),
		knowledge.BindSource("text", text.Handler{Save: save, Select: choose}),
		knowledge.BindSource("dir", dir.Handler{ResolveRoot: rootFS, Save: save, Select: choose}),
		knowledge.BindSource("auto", auto.Handler{ResolveRoot: rootFS, Save: save, Select: choose, Fetch: fetch}),
		knowledge.BindSource("url", web.Handler{Save: save, Select: choose, Fetch: fetch}),
		knowledge.BindSource("repo", repo.Handler{
			Snapshot: true, Save: save,
			Select: func(context.Context, store.Scope, source.FileInfo) (string, error) { return "snapshot", nil },
			Authorize: func(_ context.Context, s store.Scope, r repo.Repository) error {
				if !repos[r] || s != scope {
					return store.ErrNotFound
				}
				if r.URL != "" && !strings.HasPrefix(r.URL, "https://github.com/") {
					return errors.New("expected a trusted GitHub repository")
				}
				return nil
			},
		}),
	}
	return []knowledge.Option{knowledge.WithSourceHandlers(handlers), knowledge.WithParsers(parsers), knowledge.WithOriginalOpener(open)}, nil
}

func fetch(ctx context.Context, _ store.Scope, target string) (source.FileInfo, io.ReadCloser, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Host != "en.wikipedia.org" || u.User != nil {
		return source.FileInfo{}, nil, errors.New("expected an English Wikipedia URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return source.FileInfo{}, nil, err
	}
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return source.FileInfo{}, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return source.FileInfo{}, nil, fmt.Errorf("fetch page: %s", resp.Status)
	}
	return source.FileInfo{Filename: "page.html", ContentType: "text/html", Size: max(resp.ContentLength, 0)}, resp.Body, nil
}
