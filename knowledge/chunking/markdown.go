// Package chunking provides document chunking strategies and utilities.
// chunking 包提供文档分块策略和辅助工具。
package chunking

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/internal/encoding"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// chunkCounter tracks emitted semantic units while overlap budget is reserved.
// 预留重叠空间时，记录已输出的语义单元数量。
type chunkCounter int

func (c *chunkCounter) Advance() {
	*c = *c + 1
}

func (c *chunkCounter) Count() int {
	return int(*c)
}

// MarkdownChunking implements a chunking strategy optimized for markdown documents.
// 针对 Markdown 结构优化的分块策略。
type MarkdownChunking struct {
	chunkSize      int               `desc:"分块大小"`
	overlap        int               `desc:"相邻分块重叠量"`
	md             goldmark.Markdown `desc:"Markdown 解析器"`
	trimWhitespace bool              `desc:"是否去除首尾空白"`
}

// MarkdownOption represents a functional option for configuring MarkdownChunking.
// 配置 Markdown 分块的函数式选项。
type MarkdownOption func(*MarkdownChunking)

// WithMarkdownChunkSize sets the maximum size of each chunk in Unicode runes.
// 按 Unicode 码点数设置每个 Markdown 块的大小上限。
func WithMarkdownChunkSize(size int) MarkdownOption {
	return func(mc *MarkdownChunking) {
		mc.chunkSize = size
	}
}

// WithMarkdownOverlap sets the maximum number of Unicode runes to overlap between chunks.
// 按 Unicode 码点数设置 Markdown 相邻块的最大重叠量。
func WithMarkdownOverlap(overlap int) MarkdownOption {
	return func(mc *MarkdownChunking) {
		mc.overlap = overlap
	}
}

// WithMarkdownWhitespaceTrimming enables the legacy behavior that trims
// leading and trailing whitespace from the document, every line, and chunk
// boundaries.
// 启用旧版规则，去除文档、各行和分块首尾的空白。
func WithMarkdownWhitespaceTrimming() MarkdownOption {
	return func(mc *MarkdownChunking) {
		mc.trimWhitespace = true
	}
}

// NewMarkdownChunking creates a new markdown chunking strategy with options.
// 按选项创建 Markdown 分块策略。
func NewMarkdownChunking(opts ...MarkdownOption) *MarkdownChunking {
	mc := &MarkdownChunking{
		chunkSize: defaultChunkSize,
		overlap:   defaultOverlap,
		md:        goldmark.New(),
	}
	// Apply options.
	// 应用配置选项。
	for _, opt := range opts {
		opt(mc)
	}
	return mc
}

// Chunk splits the document using markdown-aware chunking.
// 根据 Markdown 结构拆分文档。
func (m *MarkdownChunking) Chunk(doc *document.Document) ([]*document.Document, error) {
	if err := validateChunkConfig(m.chunkSize, m.overlap); err != nil {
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
		m.trimWhitespace,
	)
	if isBlankText(content) {
		return nil, ErrEmptyDocument
	}

	// If content is small enough, return as single chunk.
	// 内容足够短时作为一块返回。
	if encoding.RuneCount(content) <= m.chunkSize {
		chunk := m.createMarkdownChunk(doc, content, 1)
		return []*document.Document{chunk}, nil
	}

	// Parse Markdown structure, then pack adjacent semantic units.
	// 先解析 Markdown 结构，再合并相邻语义单元。
	rawChunks := m.splitRecursively(content)
	if !m.trimWhitespace {
		rawChunks = m.coalesceWhitespaceChunks(rawChunks)
	}
	rawChunks = m.mergeAdjacentChunks(content, rawChunks)
	chunks := make([]*document.Document, 0, len(rawChunks))
	for _, chunk := range rawChunks {
		if isBlankText(chunk.content) {
			continue
		}
		chunks = append(chunks, m.createMarkdownChunkWithPath(
			doc,
			chunk.content,
			len(chunks)+1,
			chunk.headerPath,
		))
	}

	// Apply overlap if specified.
	// 已配置重叠量时添加重叠内容。
	if m.overlap > 0 {
		chunks = m.applyOverlap(content, chunks)
	}

	return chunks, nil
}

// headerSection represents a section split by a specific header level.
// 按指定标题级别划分的章节。
type headerSection struct {
	// The header text (e.g., "## Title")
	// 包含标记的标题文本，例如二级标题。
	Header string `desc:"标题"`
	// The source separator after the header
	// 原文中紧随标题的分隔符。
	separator string `desc:"分隔符"`
	// The content under this header
	// 标题下的正文。
	Content string `desc:"正文"`
	// Header level (1-6)
	// 标题级别，取值 1 至 6。
	Level int `desc:"标题层级"`
	// Header path (e.g., ["Main", "Sub", "Current"])
	// 从上级标题到当前标题的路径。
	Path []string `desc:"路径"`
}

// markdownChunk keeps structural metadata until semantic units are packed.
// 在合并语义单元前保留 Markdown 的结构元数据。
type markdownChunk struct {
	content    string   `desc:"正文内容"`
	headerPath []string `desc:"标题层级路径"`
	separator  string   `desc:"分隔符"`
}

// splitRecursively splits content by headers recursively (similar to LangChain).
// It tries to split by headers from level 1 to 6, then by double newlines, then by fixed size.
// 类似 LangChain，依次按一至六级标题递归拆分，再尝试按空行和固定大小切分。
func (m *MarkdownChunking) splitRecursively(content string) []markdownChunk {
	counter := new(chunkCounter)
	return m.splitRecursivelyWithPath(content, nil, counter, 1)
}

// splitRecursivelyWithPath splits content recursively while maintaining header path.
// 递归拆分内容，同时维护标题路径。
func (m *MarkdownChunking) splitRecursivelyWithPath(
	content string,
	headerPath []string,
	counter *chunkCounter,
	startHeaderLevel int,
) []markdownChunk {
	var chunks []markdownChunk

	contentSize := encoding.RuneCount(content)
	chunkSize := m.nextChunkSize(counter)

	// Base case: content fits in one chunk
	// 递归终止条件：一个块即可容纳全部内容。
	if contentSize <= chunkSize {
		counter.Advance()
		return []markdownChunk{newMarkdownChunk(content, headerPath)}
	}

	// Try splitting by headers from the next unprocessed level to level 6.
	// 从尚未处理的下一级标题开始，逐级尝试到六级。
	for level := startHeaderLevel; level <= 6; level++ {
		sections := m.splitByHeader(content, level)
		if len(sections) > 0 {
			// Successfully split by this header level
			// 已按当前级别的标题完成拆分。
			for _, section := range sections {
				// Skip only a genuinely empty preamble. A header without
				// body text is still source content and must be preserved.
				// 仅跳过确实为空的前言；即使标题下没有正文，也必须保留标题。
				if section.Header == "" &&
					!m.keepSectionContent(section.Content) {
					continue
				}

				fullContent := m.combineSectionContent(section)

				sectionSize := encoding.RuneCount(fullContent)
				chunkSize = m.nextChunkSize(counter)

				// Build new header path
				// 构造新的标题路径。
				var newPath []string
				if headerPath != nil {
					newPath = append([]string{}, headerPath...)
				}
				if len(section.Path) > 0 && section.Path[0] != "" {
					newPath = append(newPath, section.Path...)
				}

				if sectionSize <= chunkSize {
					// Section fits in one chunk
					// 整节内容可放入一个块。
					counter.Advance()
					chunks = append(chunks, newMarkdownChunk(fullContent, newPath))
				} else {
					// Section is too large, split recursively
					// 章节过大，继续递归拆分。
					subChunks := m.splitRecursivelyWithPath(
						fullContent,
						newPath,
						counter,
						level+1,
					)
					chunks = append(chunks, subChunks...)
				}
			}
			return chunks
		}
	}

	// No headers found or only one section, try splitting by Markdown blocks.
	// Keep fenced code intact here so blank lines inside the fence do not
	// create unrelated, undersized chunks.
	// 没有标题或只有一节时，尝试按 Markdown 块拆分。保留完整的围栏代码块，避免其中的空行产生零碎分块。
	paragraphs := splitMarkdownParagraphsWithSeparators(
		content,
		m.trimWhitespace,
	)
	if len(paragraphs) > 1 {
		chunks = m.mergeSmallParagraphsWithPath(
			paragraphs,
			headerPath,
			counter,
		)
		if len(chunks) > 0 {
			return chunks
		}
	}

	// Still too large, split at the best available text boundary. Balance the
	// final pair instead of leaving a tiny hard-split tail.
	// 仍超限时，在最合适的文本边界拆分。均衡最后两块，避免强制切分留下过短的尾块。
	remainingText := content
	for remainingText != "" {
		chunkSize = m.nextChunkSize(counter)
		chunkText, rest := splitTextWithBalancedTailAndWhitespaceTrimming(
			remainingText,
			chunkSize,
			m.splitMarkdownText,
			m.trimWhitespace,
		)
		if strings.TrimSpace(chunkText) == "" {
			textChunks := encoding.SafeSplitBySize(remainingText, chunkSize)
			chunkText = textChunks[0]
			rest = remainingText[len(chunkText):]
		}
		counter.Advance()
		chunks = append(chunks, newMarkdownChunk(chunkText, headerPath))
		remainingText = rest
	}

	return chunks
}

// splitByHeader splits content by a specific header level.
// 按指定标题级别划分章节。
func (m *MarkdownChunking) splitByHeader(content string, level int) []headerSection {
	reader := text.NewReader([]byte(content))
	doc := m.md.Parser().Parse(reader)
	source := []byte(content)

	var sections []headerSection
	lastHeaderPos := 0
	var lastHeader *headerSection

	// Walk the document to find headers at the target level
	// 遍历文档，查找目标级别的标题。
	ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		if heading, ok := node.(*ast.Heading); ok && heading.Level == level {
			// Extract heading text once so fallback strategies can reuse it.
			// 只提取一次标题文本，供各回退策略复用。
			headerText := m.extractText(heading, source)

			// Find the start of the heading line (including the # symbols).
			// 定位标题行开头，包括井号标记。
			var headingLineStart int
			if heading.Lines().Len() > 0 {
				headingLineStart = heading.Lines().At(0).Start
				// Move back to find the start of the line (before #)
				// 回退到行首，即井号之前。
				for headingLineStart > 0 && source[headingLineStart-1] != '\n' {
					headingLineStart--
				}
			} else {
				// Fallback: try to determine position from heading descendants.
				// 尝试根据标题的后代节点推断位置。
				headingLineStart = findNodeStartPos(heading, source)
			}

			// Final fallback: scan from the last known content position to find
			// the next heading line at this level.
			// 最后从已知的内容位置向后扫描，查找下一个同级标题行。
			if headingLineStart < 0 {
				headingLineStart = findHeadingLineStartFallback(source, lastHeaderPos, level, headerText)
			}
			// Keep monotonic progress to avoid invalid ranges while preserving
			// subsequent heading boundaries.
			//
			// Invariant:
			//   headingLineStart is always >= lastHeaderPos (non-decreasing).
			//   Equality is allowed when position recovery fails and we clamp to
			//   lastHeaderPos. In that case the previous range is empty and is
			//   safely dropped by the existing TrimSpace/empty-content filter.
			// 保持标题位置单调不减，避免切片越界并保留后续标题边界。定位失败时可退回上一个标题的位置；此时前一区间为空，会被已有的空内容过滤逻辑丢弃。
			headingLineStart = normalizeHeadingLineStart(headingLineStart, lastHeaderPos)

			// Save the previous section before starting a new one
			// 开始新章节前先保存上一节。
			if lastHeader != nil {
				// Extract content from last header position to current heading start
				// 截取上个标题位置到当前标题行首之间的内容。
				sectionContent := string(source[lastHeaderPos:headingLineStart])
				lastHeader.Content = sectionContent
				if lastHeader.Header != "" ||
					strings.TrimSpace(lastHeader.Content) != "" {
					sections = append(sections, *lastHeader)
				}
			} else if lastHeaderPos == 0 {
				// Content before first header
				// 首个标题之前的内容。
				if headingLineStart > 0 {
					beforeContent := string(source[0:headingLineStart])
					if m.keepSectionContent(beforeContent) {
						sections = append(sections, headerSection{
							Header:  "",
							Content: beforeContent,
							Level:   0,
							Path:    nil,
						})
					}
				}
			}

			contentStartPos, headerSeparator := markdownHeaderBoundary(
				heading,
				source,
				headingLineStart,
			)

			lastHeader = &headerSection{
				Header:    markdownHeaderContent(source, headingLineStart, level, headerText),
				separator: headerSeparator,
				Level:     level,
				Path:      []string{headerText},
				// Will be filled when we find the next header or reach the end
				// 找到下一标题或到达文末时再填充。
				Content: "",
			}
			lastHeaderPos = contentStartPos
		}

		return ast.WalkContinue, nil
	})

	// Process the last section
	// 处理最后一节。
	if lastHeader != nil {
		sectionContent := string(source[lastHeaderPos:])
		lastHeader.Content = sectionContent
		if lastHeader.Header != "" ||
			strings.TrimSpace(lastHeader.Content) != "" {
			sections = append(sections, *lastHeader)
		}
	}
	// Note: If len(sections) == 0, it means no headers found at this level.
	// We return empty slice to let caller try next level or other splitting strategies.
	// 没有找到该级别的标题时返回空切片，交由调用方尝试下一级或其他拆分策略。

	return sections
}

func markdownHeaderContent(
	source []byte,
	lineStart int,
	level int,
	headerText string,
) string {
	fallback := strings.Repeat("#", level) + " " + headerText
	lineEnd := len(source)
	if offset := bytes.IndexByte(source[lineStart:], '\n'); offset >= 0 {
		lineEnd = lineStart + offset
	}
	rawHeader := source[lineStart:lineEnd]
	if !isATXHeadingLineAtLevel(rawHeader, level) {
		return fallback
	}
	return string(bytes.TrimSuffix(rawHeader, []byte{'\r'}))
}

func markdownHeaderBoundary(
	heading ast.Node,
	source []byte,
	lineStart int,
) (int, string) {
	if heading.Lines().Len() > 0 {
		lastLine := heading.Lines().At(heading.Lines().Len() - 1)
		contentStart := lastLine.Stop
		if contentStart < len(source) && source[contentStart] == '\n' {
			return contentStart + 1, "\n"
		}
		return contentStart, ""
	}

	contentStart := findLineContentStartPos(source, lineStart)
	if contentStart > lineStart && source[contentStart-1] == '\n' {
		return contentStart, "\n"
	}
	return contentStart, ""
}

// findNodeStartPos tries to determine the start position of a heading node
// by inspecting descendant text segments. It walks back to find the beginning
// of the line (before any '#' prefix). Returns -1 if no position can be determined.
// 检查后代文本片段并回溯到井号前的行首，推断标题节点起点；无法定位时返回 -1。
func findNodeStartPos(heading ast.Node, source []byte) int {
	startPos := -1
	_ = ast.Walk(heading, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		textNode, ok := node.(*ast.Text)
		if !ok {
			return ast.WalkContinue, nil
		}
		startPos = textNode.Segment.Start
		for startPos > 0 && source[startPos-1] != '\n' {
			startPos--
		}
		return ast.WalkStop, nil
	})
	return startPos
}

// normalizeHeadingLineStart keeps headingLineStart monotonic with lastHeaderPos.
// This prevents invalid slice bounds when section ranges are computed.
// 确保标题行起点不早于上一标题的位置，防止计算章节范围时切片越界。
func normalizeHeadingLineStart(headingLineStart, lastHeaderPos int) int {
	if headingLineStart < 0 {
		return lastHeaderPos
	}
	if headingLineStart < lastHeaderPos {
		return lastHeaderPos
	}
	return headingLineStart
}

// findHeadingLineStartFallback scans source lines to find the next ATX heading
// at the target level, starting from searchFrom.
//
// Matching policy:
//   - headingText is non-empty: prefer lines that contain headingText and
//     fall back to the first same-level ATX heading.
//   - headingText is empty: match only empty ATX headings (pure marker lines),
//     and do not match arbitrary same-level headings.
//
// The scan works on byte slices to avoid per-line string allocations in large
// markdown files and ignores lines inside fenced code blocks.
// 从指定位置扫描同级 ATX 标题。标题文本非空时优先匹配包含该文本的行，否则取首个同级标题；文本为空时只匹配空标题。扫描字节切片以避免逐行分配字符串，并跳过围栏代码块。
func findHeadingLineStartFallback(source []byte, searchFrom, level int, headingText string) int {
	if len(source) == 0 || level <= 0 {
		return -1
	}
	headingTextBytes := bytes.TrimSpace([]byte(headingText))
	lineStart := normalizeFallbackSearchStart(source, searchFrom)

	firstCandidate := -1
	inFence := false
	var fenceChar byte
	var fenceLen int
	for lineStart <= len(source) {
		lineEnd := lineStart
		for lineEnd < len(source) && source[lineEnd] != '\n' {
			lineEnd++
		}
		line := source[lineStart:lineEnd]

		var handled bool
		inFence, fenceChar, fenceLen, handled = handleFallbackFenceLine(line, inFence, fenceChar, fenceLen)
		if !handled && !inFence {
			if matchPos, updatedCandidate, ok := matchFallbackHeadingLine(
				line, lineStart, level, headingTextBytes, firstCandidate,
			); ok {
				return matchPos
			} else {
				firstCandidate = updatedCandidate
			}
		}

		if lineEnd == len(source) {
			break
		}
		lineStart = lineEnd + 1
	}
	return firstCandidate
}

// normalizeFallbackSearchStart clamps searchFrom to [0,len(source)] and then
// backtracks to the beginning of the current line.
// 将搜索起点限制在源文本范围内，再回溯到当前行首。
func normalizeFallbackSearchStart(source []byte, searchFrom int) int {
	if searchFrom < 0 {
		searchFrom = 0
	}
	if searchFrom > len(source) {
		searchFrom = len(source)
	}
	for searchFrom > 0 && source[searchFrom-1] != '\n' {
		searchFrom--
	}
	return searchFrom
}

// handleFallbackFenceLine updates fenced-code-block state for a scanned line.
// handled=true means the line is a fence delimiter and should not be treated as
// a heading candidate.
// 更新围栏代码块状态。若返回 handled=true，说明当前行是围栏分隔行，不应参与标题匹配。
func handleFallbackFenceLine(
	line []byte,
	inFence bool,
	fenceChar byte,
	fenceLen int,
) (newInFence bool, newFenceChar byte, newFenceLen int, handled bool) {
	delimChar, delimLen, delimRest, ok := parseFenceDelimiter(line)
	if !ok {
		return inFence, fenceChar, fenceLen, false
	}
	if !inFence {
		return true, delimChar, delimLen, true
	}
	if delimChar == fenceChar && delimLen >= fenceLen && len(bytes.TrimSpace(delimRest)) == 0 {
		return false, fenceChar, fenceLen, true
	}
	return inFence, fenceChar, fenceLen, true
}

// matchFallbackHeadingLine evaluates whether line is a fallback match.
// It returns (matchPos, updatedFirstCandidate, ok).
// 检查当前行能否作为回退匹配，并返回位置、更新后的首个候选位置以及是否命中。
func matchFallbackHeadingLine(
	line []byte,
	lineStart int,
	level int,
	headingTextBytes []byte,
	firstCandidate int,
) (int, int, bool) {
	if !isATXHeadingLineAtLevel(line, level) {
		return -1, firstCandidate, false
	}
	if len(headingTextBytes) == 0 {
		if isEmptyATXHeadingLineAtLevel(line, level) {
			return lineStart, firstCandidate, true
		}
		return -1, firstCandidate, false
	}
	if firstCandidate < 0 {
		firstCandidate = lineStart
	}
	if bytes.Contains(line, headingTextBytes) {
		return lineStart, firstCandidate, true
	}
	return -1, firstCandidate, false
}

// isEmptyATXHeadingLineAtLevel checks whether an ATX heading line is an empty
// heading at the given level (for example: "#", "##   ", "### ###").
// 判断该行是否为指定级别的空 ATX 标题，如只有井号的行。
func isEmptyATXHeadingLineAtLevel(line []byte, level int) bool {
	if !isATXHeadingLineAtLevel(line, level) {
		return false
	}
	line = bytes.TrimSuffix(line, []byte{'\r'})
	trimmedLeft := bytes.TrimLeft(line, " ")
	rest := trimmedLeft[level:]
	if len(rest) == 0 {
		return true
	}
	rest = bytes.TrimLeft(rest, " \t")
	if len(rest) == 0 {
		return true
	}
	rest = bytes.TrimSpace(rest)
	if len(rest) == 0 {
		return true
	}
	for _, b := range rest {
		if b != '#' {
			return false
		}
	}
	return true
}

// parseFenceDelimiter parses a potential fenced code block delimiter line.
// It supports up to 3 leading spaces and requires at least 3 delimiter chars.
// 解析可能的代码围栏分隔行，行首最多允许三个空格，分隔符至少连续出现三次。
func parseFenceDelimiter(line []byte) (fenceChar byte, fenceLen int, rest []byte, ok bool) {
	line = bytes.TrimSuffix(line, []byte{'\r'})
	trimmedLeft := bytes.TrimLeft(line, " ")
	leadingSpaces := len(line) - len(trimmedLeft)
	if leadingSpaces > 3 || len(trimmedLeft) == 0 {
		return 0, 0, nil, false
	}
	first := trimmedLeft[0]
	if first != '`' && first != '~' {
		return 0, 0, nil, false
	}
	count := 0
	for count < len(trimmedLeft) && trimmedLeft[count] == first {
		count++
	}
	if count < 3 {
		return 0, 0, nil, false
	}
	return first, count, trimmedLeft[count:], true
}

// isATXHeadingLineAtLevel checks whether a line matches an ATX heading marker
// of the given level ("#", "##", ...). It allows up to 3 leading spaces.
// 判断是否为指定级别的 ATX 标题标记，允许最多三个前导空格。
func isATXHeadingLineAtLevel(line []byte, level int) bool {
	if level <= 0 {
		return false
	}
	line = bytes.TrimSuffix(line, []byte{'\r'})

	trimmedLeft := bytes.TrimLeft(line, " ")
	leadingSpaces := len(line) - len(trimmedLeft)
	if leadingSpaces > 3 {
		return false
	}
	if len(trimmedLeft) < level {
		return false
	}
	for i := 0; i < level; i++ {
		if trimmedLeft[i] != '#' {
			return false
		}
	}
	if len(trimmedLeft) == level {
		return true
	}
	next := trimmedLeft[level]
	return next == ' ' || next == '\t'
}

// findLineContentStartPos returns the index of the first character on the
// line following lineStart, used as fallback section content start.
// 返回当前行下一行的首字符索引，作为章节正文起点的备用值。
func findLineContentStartPos(source []byte, lineStart int) int {
	if lineStart < 0 {
		return 0
	}
	if lineStart >= len(source) {
		return len(source)
	}
	pos := lineStart
	for pos < len(source) && source[pos] != '\n' {
		pos++
	}
	if pos < len(source) {
		pos++
	}
	return pos
}

type markdownParagraph struct {
	content   string `desc:"正文内容"`
	separator string `desc:"分隔符"`
}

func splitMarkdownParagraphsWithWhitespaceTrimming(
	content string,
	trimWhitespace bool,
) []string {
	paragraphs := splitMarkdownParagraphsWithSeparators(
		content,
		trimWhitespace,
	)
	contents := make([]string, 0, len(paragraphs))
	for _, paragraph := range paragraphs {
		contents = append(contents, paragraph.content)
	}
	return contents
}

func splitMarkdownParagraphsWithSeparators(
	content string,
	trimWhitespace bool,
) []markdownParagraph {
	lines := strings.SplitAfter(content, "\n")
	paragraphs := make([]markdownParagraph, 0, len(lines))
	var current strings.Builder
	var pendingSeparator strings.Builder
	var fenceMarker byte
	fenceLength := 0

	flush := func() {
		paragraph := current.String()
		current.Reset()
		if paragraph == "" {
			return
		}
		if trimWhitespace {
			paragraph = strings.TrimSpace(paragraph)
			if paragraph == "" {
				return
			}
			separator := ""
			if len(paragraphs) > 0 {
				separator = "\n\n"
			}
			paragraphs = append(paragraphs, markdownParagraph{
				content:   paragraph,
				separator: separator,
			})
			pendingSeparator.Reset()
			return
		}

		body := strings.TrimSuffix(paragraph, "\n")
		trailingSeparator := paragraph[len(body):]
		separator := pendingSeparator.String()
		pendingSeparator.Reset()
		if len(paragraphs) == 0 {
			body = separator + body
			separator = ""
		}
		if body != "" {
			paragraphs = append(paragraphs, markdownParagraph{
				content:   body,
				separator: separator,
			})
		} else {
			pendingSeparator.WriteString(separator)
		}
		pendingSeparator.WriteString(trailingSeparator)
	}

	for _, line := range lines {
		marker, markerLength, rest, ok := markdownFence(line)
		if fenceMarker == 0 && ok {
			fenceMarker = marker
			fenceLength = markerLength
		} else if fenceMarker != 0 &&
			ok &&
			marker == fenceMarker &&
			markerLength >= fenceLength &&
			strings.TrimSpace(rest) == "" {
			fenceMarker = 0
			fenceLength = 0
		}

		if fenceMarker == 0 && strings.TrimSpace(line) == "" {
			flush()
			if !trimWhitespace {
				pendingSeparator.WriteString(line)
			}
			continue
		}
		current.WriteString(line)
	}
	flush()
	if !trimWhitespace && pendingSeparator.Len() > 0 {
		paragraphs = append(paragraphs, markdownParagraph{
			content: pendingSeparator.String(),
		})
	}
	return paragraphs
}

func markdownFence(line string) (byte, int, string, bool) {
	line = strings.TrimSuffix(line, "\n")
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 {
		return 0, 0, "", false
	}
	marker := trimmed[0]
	if marker != '`' && marker != '~' {
		return 0, 0, "", false
	}
	length := 1
	for length < len(trimmed) && trimmed[length] == marker {
		length++
	}
	if length < 3 {
		return 0, 0, "", false
	}
	return marker, length, trimmed[length:], true
}

// extractText extracts text content from an AST node.
// 提取语法树节点的文本内容。
func (m *MarkdownChunking) extractText(node ast.Node, source []byte) string {
	var buf bytes.Buffer
	ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch v := n.(type) {
		case *ast.Text:
			buf.Write(v.Text(source))
		case *ast.String:
			buf.Write(v.Value)
		}
		return ast.WalkContinue, nil
	})
	return buf.String()
}

// mergeSmallParagraphsWithPath merges paragraphs with header path tracking.
// 合并短段落并跟踪标题路径。
func (m *MarkdownChunking) mergeSmallParagraphsWithPath(
	paragraphs []markdownParagraph,
	headerPath []string,
	counter *chunkCounter,
) []markdownChunk {
	var chunks []markdownChunk
	var currentChunk strings.Builder

	flush := func() {
		if currentChunk.Len() == 0 {
			return
		}
		counter.Advance()
		chunks = append(
			chunks,
			newMarkdownChunk(currentChunk.String(), headerPath),
		)
		currentChunk.Reset()
	}

	for _, paragraph := range paragraphs {
		remainingText := paragraph.content
		if m.trimWhitespace {
			remainingText = m.trimBlockEdges(remainingText)
		}
		for remainingText != "" {
			chunkSize := m.nextChunkSize(counter)
			currentSize := encoding.RuneCount(currentChunk.String())
			separator := ""
			if currentSize > 0 {
				separator = paragraph.separator
			}
			remainingSize := encoding.RuneCount(remainingText)
			separatorSize := encoding.RuneCount(separator)

			if currentSize+separatorSize+remainingSize <= chunkSize {
				if separatorSize > 0 {
					currentChunk.WriteString(separator)
				}
				currentChunk.WriteString(remainingText)
				break
			}

			if currentSize > 0 {
				separatorAdded := false
				availableSize := chunkSize - currentSize - separatorSize
				if isMarkdownHeading(currentChunk.String()) && availableSize > 0 {
					var prefix string
					prefix, remainingText = m.splitMarkdownTextWithBalancedTail(
						remainingText,
						availableSize,
					)
					if prefix != "" {
						currentChunk.WriteString(separator)
						currentChunk.WriteString(prefix)
						separatorAdded = true
					}
				}
				flush()
				if !m.trimWhitespace && separator != "" && !separatorAdded {
					remainingText = separator + remainingText
				}
				continue
			}

			var prefix string
			prefix, remainingText = m.splitMarkdownTextWithBalancedTail(
				remainingText,
				chunkSize,
			)
			currentChunk.WriteString(prefix)
			if remainingText != "" {
				flush()
			}
		}
	}
	flush()
	return chunks
}

func (m *MarkdownChunking) nextChunkSize(counter *chunkCounter) int {
	if m.overlap > 0 && counter.Count() > 0 {
		return m.chunkSize - m.overlap
	}
	return m.chunkSize
}

func (m *MarkdownChunking) splitMarkdownText(
	content string,
	chunkSize int,
) (string, string) {
	return splitTextAtNaturalBoundaryWithWhitespaceTrimming(
		content,
		chunkSize,
		m.trimWhitespace,
	)
}

func (m *MarkdownChunking) splitMarkdownTextWithBalancedTail(
	content string,
	chunkSize int,
) (string, string) {
	return splitTextWithBalancedTailAndWhitespaceTrimming(
		content,
		chunkSize,
		m.splitMarkdownText,
		m.trimWhitespace,
	)
}

func (m *MarkdownChunking) trimBlockEdges(content string) string {
	if m.trimWhitespace {
		return strings.TrimSpace(content)
	}
	return strings.Trim(content, "\n")
}

func (m *MarkdownChunking) combineSectionContent(section headerSection) string {
	if section.Header == "" {
		if m.trimWhitespace {
			return m.trimBlockEdges(section.Content)
		}
		return section.Content
	}
	if m.trimWhitespace {
		content := strings.TrimSpace(section.Content)
		if content == "" {
			return section.Header
		}
		return section.Header + "\n\n" + content
	}
	return section.Header + section.separator + section.Content
}

func (m *MarkdownChunking) keepSectionContent(content string) bool {
	if m.trimWhitespace {
		return strings.TrimSpace(content) != ""
	}
	return content != ""
}

func isMarkdownHeading(content string) bool {
	content = strings.TrimSuffix(content, "\n")
	if strings.ContainsRune(content, '\n') {
		return false
	}
	line := []byte(content)
	for level := 1; level <= 6; level++ {
		if isATXHeadingLineAtLevel(line, level) {
			return true
		}
	}
	return false
}

func newMarkdownChunk(content string, headerPath []string) markdownChunk {
	return markdownChunk{
		content:    content,
		headerPath: append([]string(nil), headerPath...),
	}
}

func (m *MarkdownChunking) coalesceWhitespaceChunks(
	chunks []markdownChunk,
) []markdownChunk {
	coreSize := m.chunkSize
	if m.overlap > 0 {
		coreSize = m.chunkSize - m.overlap
	}
	queue := append([]markdownChunk(nil), chunks...)
	result := make([]markdownChunk, 0, len(chunks))
	var pending strings.Builder

	for len(queue) > 0 {
		chunk := queue[0]
		queue = queue[1:]
		if chunk.content == "" {
			continue
		}
		if isBlankText(chunk.content) {
			pending.WriteString(chunk.content)
			continue
		}

		chunkSize := coreSize
		if len(result) == 0 {
			chunkSize = m.chunkSize
		}
		if encoding.RuneCount(chunk.content) > chunkSize {
			pieces := encoding.SafeSplitBySize(chunk.content, chunkSize)
			replacement := make([]markdownChunk, 0, len(pieces)+len(queue))
			for _, piece := range pieces {
				replacement = append(
					replacement,
					newMarkdownChunk(piece, chunk.headerPath),
				)
			}
			queue = append(replacement, queue...)
			continue
		}

		if pending.Len() > 0 {
			if len(result) > 0 {
				previous := len(result) - 1
				previousSize := coreSize
				if previous == 0 {
					previousSize = m.chunkSize
				}
				updatedPrevious, remainingPending, remainingContent :=
					preserveLeadingWhitespaceWithPrevious(
						result[previous].content,
						pending.String(),
						chunk.content,
						previousSize,
						chunkSize,
					)
				result[previous].content = updatedPrevious
				pending.Reset()
				pending.WriteString(remainingPending)
				chunk.content = remainingContent
			}
			attached, remaining := attachLeadingWhitespace(
				pending.String(),
				chunk.content,
				chunkSize,
			)
			pending.Reset()
			result = append(
				result,
				newMarkdownChunk(attached, chunk.headerPath),
			)
			if remaining != "" {
				queue = append(
					[]markdownChunk{
						newMarkdownChunk(remaining, chunk.headerPath),
					},
					queue...,
				)
			}
			continue
		}
		result = append(result, chunk)
	}

	if pending.Len() > 0 && len(result) > 0 {
		last := len(result) - 1
		chunkSize := coreSize
		if last == 0 {
			chunkSize = m.chunkSize
		}
		result[last].content = attachTrailingWhitespace(
			result[last].content,
			pending.String(),
			chunkSize,
		)
	}
	return result
}

// mergeAdjacentChunks treats headings as preferred split points rather than
// mandatory chunk boundaries. Adjacent semantic units are packed in source
// order when they fit in the active chunk budget.
// 标题是优先切分点而非强制边界。空间允许时，按原文顺序合并相邻语义单元。
func (m *MarkdownChunking) mergeAdjacentChunks(
	content string,
	chunks []markdownChunk,
) []markdownChunk {
	if len(chunks) <= 1 {
		return chunks
	}

	rawContents := make([]string, len(chunks))
	for i, chunk := range chunks {
		rawContents[i] = chunk.content
	}
	separators := sourceChunkSeparators(
		content,
		rawContents,
		"\n\n",
		m.trimWhitespace,
	)
	for i := range chunks {
		chunks[i].separator = separators[i]
	}

	groups := make([][]markdownChunk, 0, len(chunks))
	currentGroup := []markdownChunk{chunks[0]}
	currentSize := encoding.RuneCount(chunks[0].content)

	for i := 1; i < len(chunks); i++ {
		nextChunk := chunks[i]
		limit := m.chunkSize
		if len(groups) > 0 {
			limit -= m.overlap
		}

		// Do not attach a heading without body text to the section before it.
		// A run of consecutive heading-only units remains open so the first
		// section with body text can absorb the whole run.
		// 不要把没有正文的标题并入前一节。连续的纯标题先保留，等下一节有正文时一并合入。
		if isMarkdownHeading(nextChunk.content) &&
			!markdownChunksOnlyHeadings(currentGroup) {
			groups = append(groups, currentGroup)
			currentGroup = []markdownChunk{nextChunk}
			currentSize = encoding.RuneCount(nextChunk.content)
			continue
		}

		nextSize := encoding.RuneCount(nextChunk.separator) +
			encoding.RuneCount(nextChunk.content)
		if currentSize+nextSize <= limit {
			currentGroup = append(currentGroup, nextChunk)
			currentSize += nextSize
			continue
		}

		groups = append(groups, currentGroup)
		currentGroup = []markdownChunk{nextChunk}
		currentSize = encoding.RuneCount(nextChunk.content)
	}
	groups = append(groups, currentGroup)
	groups = m.rebalanceMarkdownTail(groups)

	mergedChunks := make([]markdownChunk, len(groups))
	for i, group := range groups {
		mergedChunks[i] = mergeMarkdownChunkGroup(group)
	}
	return mergedChunks
}

func markdownChunksOnlyHeadings(chunks []markdownChunk) bool {
	if len(chunks) == 0 {
		return false
	}
	for _, chunk := range chunks {
		if !isMarkdownHeading(chunk.content) {
			return false
		}
	}
	return true
}

func (m *MarkdownChunking) rebalanceMarkdownTail(
	groups [][]markdownChunk,
) [][]markdownChunk {
	if len(groups) < 2 {
		return groups
	}

	leftIndex := len(groups) - 2
	rightIndex := len(groups) - 1
	left := groups[leftIndex]
	right := groups[rightIndex]
	if markdownChunksOnlyHeadings(right) {
		return groups
	}

	rightLimit := m.chunkSize - m.overlap
	leftSize := markdownChunkGroupSize(left)
	rightSize := markdownChunkGroupSize(right)
	for len(left) > 1 {
		nextLeft := left[:len(left)-1]
		moved := left[len(left)-1]
		nextRight := make([]markdownChunk, 0, len(right)+1)
		nextRight = append(nextRight, moved)
		nextRight = append(nextRight, right...)

		nextLeftSize := markdownChunkGroupSize(nextLeft)
		nextRightSize := markdownChunkGroupSize(nextRight)
		if nextRightSize > rightLimit ||
			absInt(nextLeftSize-nextRightSize) >=
				absInt(leftSize-rightSize) {
			break
		}

		left = nextLeft
		right = nextRight
		leftSize = nextLeftSize
		rightSize = nextRightSize
	}
	groups[leftIndex] = left
	groups[rightIndex] = right
	return groups
}

func markdownChunkGroupSize(chunks []markdownChunk) int {
	if len(chunks) == 0 {
		return 0
	}
	size := encoding.RuneCount(chunks[0].content)
	for i := 1; i < len(chunks); i++ {
		size += encoding.RuneCount(chunks[i].separator)
		size += encoding.RuneCount(chunks[i].content)
	}
	return size
}

func mergeMarkdownChunkGroup(chunks []markdownChunk) markdownChunk {
	var content strings.Builder
	content.WriteString(chunks[0].content)
	headerPath := append([]string(nil), chunks[0].headerPath...)
	for i := 1; i < len(chunks); i++ {
		content.WriteString(chunks[i].separator)
		content.WriteString(chunks[i].content)
		headerPath = commonMarkdownHeaderPath(
			headerPath,
			chunks[i].headerPath,
		)
	}
	return newMarkdownChunk(content.String(), headerPath)
}

func commonMarkdownHeaderPath(left, right []string) []string {
	commonLength := min(len(left), len(right))
	for i := 0; i < commonLength; i++ {
		if left[i] != right[i] {
			commonLength = i
			break
		}
	}
	if commonLength == 0 {
		return nil
	}
	return append([]string(nil), left[:commonLength]...)
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// createMarkdownChunk creates a chunk with markdown-specific metadata.
// 创建带 Markdown 专属元数据的分块。
func (m *MarkdownChunking) createMarkdownChunk(
	originalDoc *document.Document,
	content string,
	chunkNumber int,
) *document.Document {
	return m.createMarkdownChunkWithPath(originalDoc, content, chunkNumber, nil)
}

// createMarkdownChunkWithPath creates a chunk with markdown-specific metadata and header path.
// 创建带 Markdown 元数据和标题路径的分块。
func (m *MarkdownChunking) createMarkdownChunkWithPath(
	originalDoc *document.Document,
	content string,
	chunkNumber int,
	headerPath []string,
) *document.Document {
	// Create a copy of the original metadata.
	// 复制原文档的元数据。
	metadata := make(map[string]any)
	for k, v := range originalDoc.Metadata {
		metadata[k] = v
	}

	// Add chunk-specific metadata.
	// 补充分块专属的元数据。
	metadata[source.MetaChunkIndex] = chunkNumber
	metadata[source.MetaChunkSize] = encoding.RuneCount(content)

	// Add header path if available
	// 有标题路径时将其写入元数据。
	if len(headerPath) > 0 {
		metadata[source.MetaMarkdownHeaderPath] = strings.Join(headerPath, " > ")
	}

	// Generate chunk ID.
	// 生成分块标识。
	var chunkID string
	if originalDoc.ID != "" {
		chunkID = originalDoc.ID + "_" + strconv.Itoa(chunkNumber)
	} else if originalDoc.Name != "" {
		chunkID = originalDoc.Name + "_" + strconv.Itoa(chunkNumber)
	} else {
		chunkID = "chunk_" + strconv.Itoa(chunkNumber)
	}

	return &document.Document{
		ID:        chunkID,
		Name:      originalDoc.Name,
		Content:   content,
		Metadata:  metadata,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
}

// applyOverlap applies overlap between consecutive chunks.
// 在相邻块之间添加重叠内容。
func (m *MarkdownChunking) applyOverlap(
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
		"\n\n",
		m.trimWhitespace,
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
			m.overlap,
			m.chunkSize,
			separators[i],
			m.trimWhitespace,
		)
		if actualOverlap > 0 {
			metadata[source.MetaOverlappedContentSize] = encoding.RuneCount(overlappedContent)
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
