package knowledge_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

type borrowedStore struct {
	store.Store `desc:"测试用知识库存储"`
	closed      bool `desc:"是否已关闭"`
}

func (s *borrowedStore) Close() error { s.closed = true; return nil }

func TestSearchWithOnlyKnowStore(t *testing.T) {
	kb := knowledge.New(knowledge.WithKnowStore(&borrowedStore{}))
	result, err := kb.Search(context.Background(), &knowledge.SearchRequest{Query: "test"})
	if result != nil || err == nil || !strings.Contains(err.Error(), "vector store not configured") {
		t.Fatalf("expected a missing vector store error, got result %v and error %v", result, err)
	}
}

func TestWithKnowStore(t *testing.T) {
	if knowledge.New().KnowStore() != nil {
		t.Fatal("unexpected default store")
	}
	backend := &borrowedStore{}
	kb := knowledge.New(knowledge.WithKnowStore(backend))
	if kb.KnowStore() != backend {
		t.Fatal("injected store missing")
	}
	if err := kb.Close(); err != nil || backend.closed {
		t.Fatal("borrowed store closed", err)
	}
}
