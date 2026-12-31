package proto_test

import (
	"bytes"
	"context"
	"io"
	"testing"
	"testing/fstest"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader/proto"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/source/auto"
	"github.com/aqcool/cool-agent-go/knowledge/source/dir"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

type baseStore struct{ store.Store }

func (baseStore) GetKnowledge(_ context.Context, s store.Scope) (*store.Knowledge, error) {
	return &store.Knowledge{Scope: s}, nil
}

func TestProtoHandlers(t *testing.T) {
	ctx := context.Background()
	scope := store.Scope{KnowledgeID: 7}
	const name = "service.proto"
	data := []byte(`syntax = "proto3";
package test.v1;
message Record { string id=1; }
`)
	root := fstest.MapFS{name: {Data: data}, "other.proto": {Data: data}}
	var saved []byte
	save := func(_ context.Context, _ store.Scope, info source.FileInfo, r io.Reader) (string, string, error) {
		b, err := io.ReadAll(r)
		saved = b
		return info.Filename, "", err
	}
	choose := func(context.Context, store.Scope, source.FileInfo) (string, error) { return "proto", nil }
	kb := knowledge.New(knowledge.WithKnowStore(baseStore{}), knowledge.WithSourceHandlers([]knowledge.SourceBinding{
		knowledge.BindSource("file", file.Handler{Save: save, Select: choose}),
		knowledge.BindSource("dir", dir.Handler{Save: save, Select: choose}),
		knowledge.BindSource("auto", auto.Handler{Save: save, Select: choose}),
	}), knowledge.WithParser("proto", reader.Parser{Reader: proto.New()}))
	for _, tc := range []struct {
		key  string
		in   any
		want int
	}{
		{"file", file.Input{Reader: bytes.NewReader(data), Info: source.FileInfo{Filename: name, Size: int64(len(data))}}, 1},
		{"dir", dir.Input{Root: root}, 2},
		{"auto", auto.Input{Root: root, Values: []string{name}}, 1},
	} {
		count := 0
		err := kb.DispatchSource(ctx, scope, tc.key, tc.in, func(m source.Material, p extractor.Parser) error {
			doc, err := p.Parse(ctx, extractor.Input{Filename: m.Item.URI, Reader: bytes.NewReader(saved)})
			require.NoError(t, err)
			require.NotEmpty(t, doc.Blocks)
			require.Equal(t, "proto3", doc.Blocks[0].Metadata["trpc_ast_syntax"])
			require.Equal(t, "test.v1", doc.Blocks[0].Metadata["trpc_ast_package"])
			count++
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, tc.want, count)
	}
}
