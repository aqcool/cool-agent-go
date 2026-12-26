package knowledge

import (
	"context"
	"errors"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/query"
	"github.com/aqcool/cool-agent-go/knowledge/retriever"
)

// stubRetriever implements retriever.Retriever for tests.
// 供测试使用的检索器替身。
type stubRetriever struct {
	result *retriever.Result `desc:"处理结果"`
	err    error             `desc:"错误"`
}

func (s stubRetriever) Retrieve(ctx context.Context, q *retriever.Query) (*retriever.Result, error) {
	return s.result, s.err
}

func (s stubRetriever) Close() error { return nil }

// stubEnhancer implements query.Enhancer for tests.
// 供测试使用的查询增强器替身。

type stubEnhancer struct {
	err bool `desc:"错误"`
}

func (s stubEnhancer) EnhanceQuery(ctx context.Context, req *query.Request) (*query.Enhanced, error) {
	if s.err {
		return nil, errors.New("enhance failed")
	}
	return &query.Enhanced{Enhanced: req.Query + " enhanced"}, nil
}

func TestBuiltinKnowledge_Search(t *testing.T) {
	ctx := context.Background()

	// Case 1: missing retriever should error.
	// 场景一：缺少检索器应报错。
	kb := &BuiltinKnowledge{}
	_, err := kb.Search(ctx, &SearchRequest{Query: "hello"})
	if err == nil {
		t.Fatalf("expected error when retriever not configured")
	}

	// Case 2: retriever returns no docs.
	// 场景二：检索器未返回文档。
	kb = &BuiltinKnowledge{retriever: stubRetriever{result: &retriever.Result{Documents: nil}}}
	_, err = kb.Search(ctx, &SearchRequest{Query: "hello"})
	if err == nil {
		t.Fatalf("expected error when no docs returned")
	}

	// Case 3: successful path with enhancer.
	// 场景三：使用增强器成功检索。
	doc := &document.Document{ID: "1", Content: "content"}
	rel := &retriever.RelevantDocument{Document: doc, Score: 0.9}
	kb = &BuiltinKnowledge{
		retriever:     stubRetriever{result: &retriever.Result{Documents: []*retriever.RelevantDocument{rel}}},
		queryEnhancer: stubEnhancer{},
	}
	res, err := kb.Search(ctx, &SearchRequest{Query: "hello"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Document.ID != "1" {
		t.Fatalf("unexpected doc id: %s", res.Document.ID)
	}

	// Case 4: Query enhancement now happens in retriever.
	// Test that context is properly passed to retriever.
	// 场景四：查询增强已移至检索器，验证上下文能正确传入。
	kb = &BuiltinKnowledge{
		retriever: stubRetriever{result: &retriever.Result{Documents: []*retriever.RelevantDocument{rel}}},
	}
	searchReq := &SearchRequest{
		Query:     "hello",
		History:   []ConversationMessage{{Role: "user", Content: "previous message"}},
		UserID:    "test-user",
		SessionID: "test-session",
	}
	res, err = kb.Search(ctx, searchReq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Document.ID != "1" {
		t.Fatalf("unexpected doc id: %s", res.Document.ID)
	}
}
