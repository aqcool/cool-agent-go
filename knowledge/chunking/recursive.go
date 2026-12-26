// Package chunking provides document chunking strategies and utilities.
// chunking 包提供文档分块策略和辅助工具。
package chunking

import (
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/encoding"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

// RecursiveChunking implements a recursive chunking strategy that uses a hierarchy of separators.
// 按分隔符的优先级递归切分文档。
type RecursiveChunking struct {
	chunkSize      int      `desc:"分块大小"`
	overlap        int      `desc:"相邻分块重叠量"`
	separators     []string `desc:"分隔符列表"`
	trimWhitespace bool     `desc:"是否去除首尾空白"`
}

// RecursiveOption represents a functional option for configuring RecursiveChunking.
// 用于配置递归分块的函数式选项。
type RecursiveOption func(*RecursiveChunking)

// WithRecursiveChunkSize sets the maximum size of each chunk in Unicode runes.
// 以 Unicode 码点数设置每块的最大长度。
func WithRecursiveChunkSize(size int) RecursiveOption {
	return func(rc *RecursiveChunking) {
		rc.chunkSize = size
	}
}

// WithRecursiveOverlap sets the maximum number of Unicode runes to overlap between chunks.
// 按 Unicode 码点数指定相邻块的最大重叠量。
func WithRecursiveOverlap(overlap int) RecursiveOption {
	return func(rc *RecursiveChunking) {
		rc.overlap = overlap
	}
}

// WithRecursiveSeparators sets the separators to use in priority order.
// 按优先级指定分隔符。
func WithRecursiveSeparators(separators []string) RecursiveOption {
	return func(rc *RecursiveChunking) {
		rc.separators = separators
	}
}

// WithRecursiveWhitespaceTrimming enables the legacy behavior that trims
// leading and trailing whitespace from the document, every line, and chunk
// boundaries.
// 启用原先的裁剪规则，去除文档、每行及各块首尾的空白。
func WithRecursiveWhitespaceTrimming() RecursiveOption {
	return func(rc *RecursiveChunking) {
		rc.trimWhitespace = true
	}
}

// NewRecursiveChunking creates a new recursive chunking strategy with options.
// 根据选项创建递归分块策略。
func NewRecursiveChunking(opts ...RecursiveOption) *RecursiveChunking {
	rc := &RecursiveChunking{
		chunkSize: defaultChunkSize,
		overlap:   defaultOverlap,
		separators: []string{
			"\n\n",
			"\n",
			"。", "！", "？",
			". ", "! ", "? ",
			"; ", "；",
			", ", "，",
			" ",
			"",
		},
	}
	// Apply options.
	// 应用配置选项。
	for _, opt := range opts {
		opt(rc)
	}
	return rc
}

// Chunk splits the document using true recursive logic with separator hierarchy.
// 按分隔符层级递归拆分文档。
func (r *RecursiveChunking) Chunk(doc *document.Document) ([]*document.Document, error) {
	if err := validateChunkConfig(r.chunkSize, r.overlap); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNilDocument
	}

	if doc.IsEmpty() {
		return nil, ErrEmptyDocument
	}

	content := cleanTextWithWhitespaceTrimming(
		doc.Content,
		r.trimWhitespace,
	)
	if isBlankText(content) {
		return nil, ErrEmptyDocument
	}
	coreSize := r.chunkSize
	if r.overlap > 0 {
		coreSize = r.chunkSize - r.overlap
	}
	fragments := r.recursiveSplit(content, r.separators, coreSize)
	textChunks := r.mergeFragments(fragments, r.chunkSize, coreSize)
	if !r.trimWhitespace {
		textChunks = coalesceWhitespaceChunks(
			textChunks,
			r.chunkSize,
			coreSize,
		)
	}
	chunks := make([]*document.Document, 0, len(textChunks))
	for _, chunkText := range textChunks {
		if isBlankText(chunkText) {
			continue
		}
		chunks = append(chunks, createChunk(doc, chunkText, len(chunks)+1))
	}

	// Apply overlap if specified.
	// 已配置重叠量时添加重叠内容。
	if r.overlap > 0 {
		chunks = r.applyOverlap(content, chunks)
	}
	return chunks, nil
}

// recursiveSplit is the core recursive function that splits text using separator hierarchy.
// 按分隔符层级切分文本的核心递归函数。
func (r *RecursiveChunking) recursiveSplit(
	text string,
	separators []string,
	maxSize int,
) []string {
	if encoding.RuneCount(text) <= maxSize {
		return []string{text}
	}

	if len(separators) == 0 {
		return []string{text}
	}

	separator := separators[0]
	if separator == "" {
		// Keep the unbroken text intact here. mergeFragments applies the final
		// UTF-8-safe rune fallback while filling the active chunk budget.
		// 这里先保留连续文本，最后由 mergeFragments 根据剩余容量按完整码点切分，以保证 UTF-8 有效。
		return []string{text}
	}
	if !strings.Contains(text, separator) {
		return r.recursiveSplit(text, separators[1:], maxSize)
	}

	// Keep separators attached while recursively refining oversized pieces.
	// This lets the merge step rebuild readable paragraphs and sentences.
	// 继续拆分超长片段时保留分隔符，以便合并阶段还原可读的段落和句子。
	splits := strings.SplitAfter(text, separator)
	separatorRunes := []rune(separator)
	if len(separatorRunes) == 1 &&
		isSentencePunctuation(separatorRunes[0]) {
		lastNonEmpty := -1
		for i := range splits {
			splitRunes := []rune(splits[i])
			clusterEnd := 0
			for clusterEnd < len(splitRunes) &&
				isSentencePunctuation(splitRunes[clusterEnd]) {
				clusterEnd++
			}
			if lastNonEmpty >= 0 && clusterEnd > 0 {
				splits[lastNonEmpty] += string(splitRunes[:clusterEnd])
				splits[i] = string(splitRunes[clusterEnd:])
			}
			if splits[i] != "" {
				lastNonEmpty = i
			}
		}
	}
	var fragments []string
	for _, split := range splits {
		if split == "" {
			continue
		}
		if encoding.RuneCount(split) <= maxSize {
			fragments = append(fragments, split)
		} else {
			fragments = append(
				fragments,
				r.recursiveSplit(split, separators[1:], maxSize)...,
			)
		}
	}
	return fragments
}

func (r *RecursiveChunking) mergeFragments(
	fragments []string,
	firstChunkSize int,
	nextChunkSize int,
) []string {
	var chunks []string
	var current strings.Builder
	currentSize := 0

	flush := func() {
		content, ok := r.finalizeFragment(current.String())
		if ok {
			chunks = append(chunks, content)
		}
		current.Reset()
		currentSize = 0
	}

	for _, fragment := range fragments {
		if fragment == "" {
			continue
		}
		chunkSize := nextChunkSize
		if len(chunks) == 0 {
			chunkSize = firstChunkSize
		}
		fragmentSize := encoding.RuneCount(fragment)
		if currentSize+fragmentSize <= chunkSize {
			current.WriteString(fragment)
			currentSize += fragmentSize
			continue
		}
		if fragmentSize <= nextChunkSize {
			flush()
			current.WriteString(fragment)
			currentSize = fragmentSize
			continue
		}

		// No configured separator can refine this fragment. Fill the current
		// budget with rune-safe pieces and continue with the smaller overlap
		// core budget for subsequent chunks.
		// 已无可用分隔符，按完整码点填满当前块，后续各块扣除重叠空间后继续填充。
		remaining := []rune(fragment)
		for len(remaining) > 0 {
			chunkSize = nextChunkSize
			if len(chunks) == 0 {
				chunkSize = firstChunkSize
			}
			available := chunkSize - currentSize
			if available <= 0 {
				flush()
				continue
			}
			take := min(available, len(remaining))
			rebalanced := false
			if len(remaining) > available {
				minimumTailSize := max(1, available/2)
				tailSize := len(remaining) - take
				if tailSize < minimumTailSize {
					balancedTake := len(remaining) - minimumTailSize
					if balancedTake > 0 && balancedTake <= available {
						take = balancedTake
						rebalanced = true
					}
				}
			}
			if safeTake := safeTextSplitPosition(remaining, take); safeTake != take {
				take = safeTake
				rebalanced = true
			}
			current.WriteString(string(remaining[:take]))
			currentSize += take
			remaining = remaining[take:]
			if currentSize == chunkSize || rebalanced {
				flush()
			}
		}
	}
	flush()
	return chunks
}

func (r *RecursiveChunking) finalizeFragment(content string) (string, bool) {
	if r.trimWhitespace {
		content = strings.TrimSpace(content)
	}
	return content, content != ""
}

// applyOverlap applies overlap between consecutive chunks.
// 在相邻块之间添加重叠内容。
func (r *RecursiveChunking) applyOverlap(
	content string,
	chunks []*document.Document,
) []*document.Document {
	if len(chunks) <= 1 {
		return chunks
	}
	rawContents := make([]string, len(chunks))
	for i, chunk := range chunks {
		rawContents[i] = chunk.Content
	}
	separators := sourceChunkSeparators(
		content,
		rawContents,
		" ",
		r.trimWhitespace,
	)
	overlappedChunks := []*document.Document{chunks[0]}
	for i := 1; i < len(chunks); i++ {
		// Create new metadata for overlapped chunk.
		// 为带重叠内容的分块创建新元数据。
		metadata := make(map[string]any)
		for k, v := range chunks[i].Metadata {
			metadata[k] = v
		}

		overlappedContent, actualOverlap := joinWithOverlapMode(
			overlappedChunks[len(overlappedChunks)-1].Content,
			chunks[i].Content,
			r.overlap,
			r.chunkSize,
			separators[i],
			r.trimWhitespace,
		)
		if actualOverlap > 0 {
			metadata[source.MetaOverlappedContentSize] =
				encoding.RuneCount(overlappedContent)
		}
		overlappedChunk := &document.Document{
			ID:        chunks[i].ID,
			Name:      chunks[i].Name,
			Content:   overlappedContent,
			Metadata:  metadata,
			CreatedAt: chunks[i].CreatedAt,
			UpdatedAt: chunks[i].UpdatedAt,
		}
		overlappedChunks = append(overlappedChunks, overlappedChunk)
	}
	return overlappedChunks
}
