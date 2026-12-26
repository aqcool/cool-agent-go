package query

import "testing"

func TestPassthroughEnhancer(t *testing.T) {
	pe := NewPassthroughEnhancer()
	req := &Request{Query: "hello"}
	enhanced, err := pe.EnhanceQuery(nil, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if enhanced.Enhanced != "hello" {
		t.Fatalf("expected same query")
	}
	if len(enhanced.Keywords) != 1 || enhanced.Keywords[0] != "hello" {
		t.Fatalf("keywords mismatch")
	}
}

// TestPassthroughEnhancer_WithOptions tests constructor with options.
// 测试带选项的构造函数。
func TestPassthroughEnhancer_WithOptions(t *testing.T) {
	// Test with a mock option function to cover the option loop.
	// 用模拟选项函数覆盖遍历选项的逻辑。
	optionCalled := false
	mockOption := func(p *PassthroughEnhancer) {
		optionCalled = true
	}

	pe := NewPassthroughEnhancer(mockOption)
	if !optionCalled {
		t.Fatal("option function was not called")
	}

	// Verify the enhancer still works correctly.
	// 验证增强器仍正常工作。
	req := &Request{Query: "test"}
	enhanced, err := pe.EnhanceQuery(nil, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if enhanced.Enhanced != "test" {
		t.Fatalf("expected same query, got %s", enhanced.Enhanced)
	}
}
