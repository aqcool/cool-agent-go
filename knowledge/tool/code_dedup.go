package tool

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/aqcool/cool-agent-go/agent"
)

// defaultMaxDedupKeysPerInvocation caps the number of unique code chunk keys
// tracked per invocation. When the cap is exceeded, the oldest-inserted keys
// are evicted. This is a safety net against pathological prompts that loop
// through a code search tool many times within a single user turn.
// 限制单次调用跟踪的唯一代码块键数，超限淘汰最早插入的键，避免单轮反复搜索导致内存持续增长。
const defaultMaxDedupKeysPerInvocation = 1024

const codeDedupRuntimeStateKey = "tool:code_search:dedup_state"

// codeDedupStore keeps a per-invocation set of already-seen code chunk keys.
// It stores the per-turn state on the invocation itself, so the dedup cache
// naturally disappears when the invocation finishes instead of accumulating on
// the long-lived tool instance.
// 在调用实例上记录已见代码块键，随本轮调用结束而释放，避免长期驻留在工具实例上。
type codeDedupStore struct {
	mu sync.Mutex `desc:"保护共享状态的锁"`
	// maxKeys caps the number of unique keys tracked per invocation. When
	// <= 0, defaultMaxDedupKeysPerInvocation is used.
	// 单次调用可跟踪的唯一键上限，非正值使用默认上限。
	maxKeys int `desc:"键数量上限"`
}

type dedupEntry struct {
	mu   sync.Mutex               `desc:"保护共享状态的锁"`
	keys map[string]dedupKeyState `desc:"键列表"`
	// order tracks insertion order so that we can evict the oldest keys when
	// the per-invocation cap is reached.
	// 记录插入顺序，达到上限时淘汰最早的键。
	order []string `desc:"处理顺序"`
}

type dedupKeyState struct {
	hasContent bool `desc:"是否包含正文"`
}

func newCodeDedupStore() *codeDedupStore {
	return &codeDedupStore{}
}

// newCodeDedupStoreWithCap creates a dedup store with a custom per-invocation
// key cap. Non-positive values fall back to defaultMaxDedupKeysPerInvocation.
// 创建可指定单次调用键数上限的去重存储，非正值使用默认值。
func newCodeDedupStoreWithCap(maxKeys int) *codeDedupStore {
	return &codeDedupStore{maxKeys: maxKeys}
}

// filter removes documents whose dedup key was already returned in previous
// calls under the same invocation.
//
// Return contract:
//   - When all documents are new: resp.Documents is kept as-is and Message is
//     rewritten to "Found N relevant document(s)" style text.
//   - When some documents are duplicates: only the new documents are kept in
//     resp.Documents and Message reports how many duplicates were omitted.
//   - When every top result was already returned in previous calls: the
//     response is NOT converted to an error. Instead, resp.Documents is set to
//     an empty (non-nil) slice and Message is rewritten to explicitly tell the
//     LLM that all top results were duplicates and that it should vary the
//     query/filter/repo before searching again. Callers must therefore handle
//     the empty-documents case without treating it as a failure.
//
// 过滤本轮已返回的文档。全部为新文档时保留原列表并报告数量；部分重复时只保留新文档并报告省略数；全部重复时返回非 nil 的空切片并提示模型更换查询、过滤条件或仓库，不应视为失败。
func (s *codeDedupStore) filter(ctx context.Context, resp *KnowledgeSearchResponse) *KnowledgeSearchResponse {
	if resp == nil || len(resp.Documents) == 0 {
		return resp
	}
	invocation, ok := agent.InvocationFromContext(ctx)
	if !ok || invocation == nil {
		// No invocation context means we cannot safely scope the dedup set;
		// fall back to a no-op rather than leaking state across requests.
		// 缺少调用上下文时直接放行，避免在不同请求间共享去重状态。
		return resp
	}

	entry := s.loadOrCreate(invocation)
	entry.mu.Lock()
	defer entry.mu.Unlock()

	kept := make([]*DocumentResult, 0, len(resp.Documents))
	var skipped int
	for _, doc := range resp.Documents {
		key := codeDedupKey(doc)
		if key == "" {
			kept = append(kept, doc)
			continue
		}
		hasContent := doc.Text != ""
		if state, seen := entry.keys[key]; seen {
			if hasContent && !state.hasContent {
				entry.keys[key] = dedupKeyState{hasContent: true}
				kept = append(kept, doc)
				continue
			}
			skipped++
			continue
		}
		entry.keys[key] = dedupKeyState{hasContent: hasContent}
		entry.order = append(entry.order, key)
		maxKeys := s.maxKeys
		if maxKeys <= 0 {
			maxKeys = defaultMaxDedupKeysPerInvocation
		}
		if len(entry.order) > maxKeys {
			// Evict the oldest key to bound memory usage.
			// 淘汰最早插入的键以限制内存使用。
			oldest := entry.order[0]
			entry.order = entry.order[1:]
			delete(entry.keys, oldest)
		}
		kept = append(kept, doc)
	}

	resp.Documents = kept
	if skipped == 0 {
		return resp
	}
	if len(kept) == 0 {
		resp.Message = fmt.Sprintf(
			"All %d top results were already returned in previous calls within this turn. "+
				"Try a different query, a different filter, or a different repo/scope before searching again.",
			skipped,
		)
		return resp
	}
	resp.Message = fmt.Sprintf(
		"Found %d relevant document(s); %d duplicate result(s) from previous calls were omitted.",
		len(kept), skipped,
	)
	return resp
}

func (s *codeDedupStore) loadOrCreate(invocation *agent.Invocation) *dedupEntry {
	s.mu.Lock()
	defer s.mu.Unlock()

	if invocation.RunOptions.RuntimeState == nil {
		invocation.RunOptions.RuntimeState = make(map[string]any, 1)
	}
	if v, ok := invocation.RunOptions.RuntimeState[codeDedupRuntimeStateKey]; ok {
		if entry, ok := v.(*dedupEntry); ok && entry != nil {
			return entry
		}
	}
	e := &dedupEntry{keys: make(map[string]dedupKeyState)}
	invocation.RunOptions.RuntimeState[codeDedupRuntimeStateKey] = e
	return e
}

// codeDedupKey returns a stable key identifying the underlying code chunk.
//
// Document ID is preferred because graph-backed code nodes use generated graph
// IDs.
//
// Fallback preference order (after the optional repo prefix):
//  1. AST fully-qualified symbol name (most specific for code entities).
//  2. file_path + line range (covers chunks that have no full_name but still
//     map to a unique span, e.g. markdown or raw text chunks).
//  3. file_path alone (coarse but non-empty for file-level documents).
//
// Returns an empty string when none of the keys are present, in which case
// the caller should keep the document without deduplication.
// 优先使用文档标识作为稳定键，以兼容图节点生成的标识；否则可加仓库前缀，依次尝试符号全名、文件路径加行范围、单独文件路径。均缺失时返回空键，保留文档不去重。
func codeDedupKey(doc *DocumentResult) string {
	if doc == nil {
		return ""
	}
	if doc.ID != "" {
		return "id:" + doc.ID
	}
	md := doc.Metadata
	if md == nil {
		return ""
	}
	repo, _ := stringFromMeta(md, "trpc_ast_repo_name")
	prefix := ""
	if repo != "" {
		prefix = "repo:" + repo + "|"
	}
	if v, ok := stringFromMeta(md, "trpc_ast_full_name"); ok && v != "" {
		return prefix + "full_name:" + v
	}
	filePath, _ := stringFromMeta(md, "trpc_ast_file_path")
	lineStart, _ := scalarFromMeta(md, "trpc_ast_line_start")
	lineEnd, _ := scalarFromMeta(md, "trpc_ast_line_end")
	if filePath != "" && (lineStart != "" || lineEnd != "") {
		return fmt.Sprintf("%sspan:%s:%s-%s", prefix, filePath, lineStart, lineEnd)
	}
	if filePath != "" {
		return prefix + "file:" + filePath
	}
	return ""
}

func stringFromMeta(md map[string]any, key string) (string, bool) {
	v, ok := md[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// scalarFromMeta stringifies simple scalar values (int/float/string) so that
// they can be composed into a deterministic dedup key. Non-scalar values fall
// back to fmt.Sprint which is still deterministic for our purposes.
// 将简单标量转为字符串以构造稳定的去重键，其他值回退到 fmt.Sprint。
func scalarFromMeta(md map[string]any, key string) (string, bool) {
	v, ok := md[key]
	if !ok || v == nil {
		return "", false
	}
	switch t := v.(type) {
	case string:
		return t, true
	case int:
		return fmt.Sprintf("%d", t), true
	case int64:
		return fmt.Sprintf("%d", t), true
	case float64:
		// JSON numbers decode as float64; keep int form when possible.
		// JSON 数字解码为 float64，能表示为整数时保留整数形式。
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t)), true
		}
		// Use the shortest representation that preserves full float64 precision
		// so that two distinct values never collapse onto the same dedup key.
		// 使用能保留 float64 完整精度的最短表示，避免不同值生成相同去重键。
		return strconv.FormatFloat(t, 'f', -1, 64), true
	default:
		return fmt.Sprint(v), true
	}
}
