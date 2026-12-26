package encoding

import (
	"strings"
	"unicode/utf8"
)

// SafeSplit splits text at a specific character position while respecting UTF-8 boundaries.
// This ensures that no UTF-8 characters are broken in the middle.
// 按字符位置切分，避免截断 UTF-8 字符。
func SafeSplit(text string, pos int) (string, string) {
	if pos <= 0 {
		return "", text
	}

	charCount := RuneCount(text)
	if pos >= charCount {
		return text, ""
	}

	// Convert character position to byte position.
	// 将字符位置转换为字节位置。
	bytePos := charToBytePos(text, pos)
	if bytePos == -1 {
		return "", text
	}

	return text[:bytePos], text[bytePos:]
}

// SafeSplitBySize splits text into chunks of specified character size while respecting UTF-8 boundaries.
// The size parameter represents the number of characters (runes), not bytes.
// 按指定字符数而非字节数分块，保持 UTF-8 字符完整。
func SafeSplitBySize(text string, size int) []string {
	if size <= 0 {
		return []string{text}
	}

	if text == "" {
		return []string{""}
	}

	var chunks []string
	remainingText := text

	for len(remainingText) > 0 {
		// Convert character size to byte position.
		// 将字符数换算为字节位置。
		bytePos := charToBytePos(remainingText, size)
		if bytePos == -1 {
			// If we can't find the position, take the remaining text.
			// 找不到目标位置时取全部剩余文本。
			chunks = append(chunks, remainingText)
			break
		}

		// Find the safe split point for this chunk.
		// 确定当前分块的安全切分点。
		splitPoint := findSafeSplitPoint(remainingText, bytePos)

		// Extract the chunk.
		// 提取分块。
		chunk := remainingText[:splitPoint]
		chunks = append(chunks, chunk)

		// Update remaining text.
		// 更新剩余文本。
		remainingText = remainingText[splitPoint:]
	}

	return chunks
}

// SafeSplitBySeparator splits text by separator while ensuring UTF-8 safety.
// This is similar to strings.Split but guarantees UTF-8 boundary integrity.
// 类似 strings.Split，按分隔符切分并保持 UTF-8 边界完整。
func SafeSplitBySeparator(text, separator string) []string {
	if separator == "" {
		// Split by individual characters (runes).
		// 按单个字符切分。
		return splitByRunes(text)
	}

	// Use standard strings.Split for non-empty separators as they're already safe.
	// 分隔符非空时可直接使用 strings.Split。
	return strings.Split(text, separator)
}

// SafeSubstring extracts a substring from text while respecting UTF-8 boundaries.
// start and end are character positions (not byte positions).
// 按字符位置而非字节位置提取子串，保持 UTF-8 字符完整。
func SafeSubstring(text string, start, end int) string {
	if start < 0 || end < start {
		return ""
	}

	charCount := RuneCount(text)
	if start >= charCount {
		return ""
	}

	// Convert character positions to byte positions.
	// 将字符位置换算为字节位置。
	startByte := charToBytePos(text, start)
	if startByte == -1 {
		return ""
	}

	endByte := charToBytePos(text, end)
	if endByte == -1 {
		endByte = len(text)
	}

	// Ensure we don't exceed text boundaries.
	// 避免超出文本范围。
	if endByte > len(text) {
		endByte = len(text)
	}

	// Find safe boundaries.
	// 查找安全边界。
	startByte = findSafeSplitPoint(text, startByte)
	endByte = findSafeSplitPoint(text, endByte)

	return text[startByte:endByte]
}

// SafeOverlap extracts the last n characters from text while respecting UTF-8 boundaries.
// This is useful for creating overlapping chunks.
// 安全提取末尾 n 个字符，用于生成重叠分块。
func SafeOverlap(text string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= utf8.RuneCountInString(text) {
		return text
	}

	// Find the starting position for overlap.
	// 查找重叠部分的起点。
	charCount := utf8.RuneCountInString(text)
	startChar := charCount - n

	// Convert to byte position and find safe boundary.
	// 换算为字节位置并查找安全边界。
	startByte := charToBytePos(text, startChar)
	if startByte == -1 {
		return ""
	}

	startByte = findSafeSplitPoint(text, startByte)
	return text[startByte:]
}

// findSafeSplitPoint finds a safe point to split text without breaking UTF-8 characters.
// 查找不会截断 UTF-8 字符的切分点。
func findSafeSplitPoint(text string, targetPos int) int {
	if targetPos <= 0 {
		return 0
	}
	if targetPos >= len(text) {
		return len(text)
	}

	// Start from the target position and work backwards to find a safe boundary.
	// 从目标位置向前寻找安全边界。
	for i := targetPos; i > 0; i-- {
		if isValidUTF8Boundary(text, i) {
			return i
		}
	}

	// If no safe boundary found backwards, try to find the next safe boundary.
	// 向前未找到时改为向后查找。
	for i := targetPos; i < len(text); i++ {
		if isValidUTF8Boundary(text, i) {
			return i
		}
	}

	// Last resort: return the entire text.
	// 最后回退到返回全文。
	return len(text)
}

// isValidUTF8Boundary checks if a given position is a valid UTF-8 boundary.
// 判断指定位置是否为有效的 UTF-8 边界。
func isValidUTF8Boundary(text string, pos int) bool {
	if pos <= 0 || pos >= len(text) {
		return true
	}

	// Check if the byte at this position is the start of a UTF-8 sequence.
	// UTF-8 start bytes have the pattern: 0xxxxxxx, 110xxxxx, 1110xxxx, or 11110xxx.
	// 检查当前字节是否符合上述 UTF-8 起始字节模式。
	b := text[pos]
	return (b & 0xC0) != 0x80
}

// splitByRunes splits text into individual runes (characters) safely.
// 安全拆分为单个字符。
func splitByRunes(text string) []string {
	var splits []string
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		if r == utf8.RuneError {
			// Handle invalid UTF-8 sequences gracefully.
			// 妥善处理无效 UTF-8 序列。
			splits = append(splits, text)
			break
		}
		splits = append(splits, string(r))
		text = text[size:]
	}
	return splits
}

// charToBytePos converts a character position to a byte position.
// 将字符位置换算为字节位置。
func charToBytePos(text string, charPos int) int {
	if charPos < 0 {
		return -1
	}

	bytePos := 0
	for i := 0; i < charPos && bytePos < len(text); i++ {
		_, size := utf8.DecodeRuneInString(text[bytePos:])
		if size == 0 {
			return -1
		}
		bytePos += size
	}

	return bytePos
}

// ValidateUTF8 checks if a string is valid UTF-8 and returns a cleaned version.
// If the string contains invalid UTF-8 sequences, it attempts to clean them.
// 校验 UTF-8，尝试清理无效序列并返回清理后的字符串。
func ValidateUTF8(text string) string {
	if utf8.ValidString(text) {
		return text
	}

	// Clean invalid UTF-8 sequences.
	// 清理无效 UTF-8 序列。
	var cleaned strings.Builder
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		if r == utf8.RuneError {
			// Skip invalid sequences.
			// 跳过无效序列。
			text = text[1:]
			continue
		}
		cleaned.WriteRune(r)
		text = text[size:]
	}

	return cleaned.String()
}

// RuneCount returns the number of characters (runes) in the text.
// This is more accurate than len() for multi-byte characters.
// 按字符计数；对于多字节字符，len 统计的是字节数。
func RuneCount(text string) int {
	return utf8.RuneCountInString(text)
}

// IsValidUTF8 checks if a string contains only valid UTF-8 sequences.
// 检查字符串是否只包含有效 UTF-8 序列。
func IsValidUTF8(text string) bool {
	return utf8.ValidString(text)
}
