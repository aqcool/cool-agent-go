package encoding

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestSafeSplit tests the SafeSplit function with various UTF-8 scenarios.
// 测试多种 UTF-8 文本的安全切分。
func TestSafeSplit(t *testing.T) {
	testCases := []struct {
		name     string    `desc:"测试用例名称"`
		text     string    `desc:"文本内容"`
		pos      int       `desc:"当前位置"`
		expected [2]string `desc:"预期结果"`
	}{
		{
			name:     "empty string",
			text:     "",
			pos:      5,
			expected: [2]string{"", ""},
		},
		{
			name:     "ASCII text",
			text:     "Hello World",
			pos:      5,
			expected: [2]string{"Hello", " World"},
		},
		{
			name:     "Chinese text",
			text:     "人工智能",
			pos:      2,
			expected: [2]string{"人工", "智能"},
		},
		{
			name:     "mixed text",
			text:     "AI人工智能",
			pos:      2,
			expected: [2]string{"AI", "人工智能"},
		},
		{
			name:     "position at UTF-8 boundary",
			text:     "测试文本",
			pos:      3,
			expected: [2]string{"测试文", "本"},
		},
		{
			name:     "position in middle of UTF-8 character",
			text:     "测试文本",
			pos:      1,
			expected: [2]string{"测", "试文本"},
		},
		{
			name:     "position at zero",
			text:     "Hello",
			pos:      0,
			expected: [2]string{"", "Hello"},
		},
		{
			name:     "negative position",
			text:     "Hello",
			pos:      -1,
			expected: [2]string{"", "Hello"},
		},
		{
			name:     "position beyond text",
			text:     "Hello",
			pos:      100,
			expected: [2]string{"Hello", ""},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			left, right := SafeSplit(tc.text, tc.pos)
			result := [2]string{left, right}

			if result != tc.expected {
				t.Errorf("SafeSplit(%q, %d) = %v, expected %v",
					tc.text, tc.pos, result, tc.expected)
			}

			// Verify that both parts are valid UTF-8.
			// 验证两部分均为有效 UTF-8。
			if !utf8.ValidString(left) {
				t.Errorf("left part contains invalid UTF-8: %q", left)
			}
			if !utf8.ValidString(right) {
				t.Errorf("right part contains invalid UTF-8: %q", right)
			}
		})
	}
}

// TestSafeSplitBySize tests the SafeSplitBySize function.
// 测试按指定大小安全分块。
func TestSafeSplitBySize(t *testing.T) {
	testCases := []struct {
		name     string   `desc:"测试用例名称"`
		text     string   `desc:"文本内容"`
		size     int      `desc:"大小"`
		expected []string `desc:"预期结果"`
	}{
		{
			name:     "empty text",
			text:     "",
			size:     5,
			expected: []string{""},
		},
		{
			name:     "text smaller than size",
			text:     "Hello",
			size:     10,
			expected: []string{"Hello"},
		},
		{
			name:     "exact size",
			text:     "HelloWorld",
			size:     10,
			expected: []string{"HelloWorld"},
		},
		{
			name:     "multiple chunks",
			text:     "HelloWorld",
			size:     5,
			expected: []string{"Hello", "World"},
		},
		{
			name:     "Chinese text chunks",
			text:     "人工智能机器学习",
			size:     2,
			expected: []string{"人工", "智能", "机器", "学习"},
		},
		{
			name:     "mixed text chunks",
			text:     "AI人工智能",
			size:     2,
			expected: []string{"AI", "人工", "智能"},
		},
		{
			name:     "size zero",
			text:     "Hello",
			size:     0,
			expected: []string{"Hello"},
		},
		{
			name:     "negative size",
			text:     "Hello",
			size:     -1,
			expected: []string{"Hello"},
		},
		{
			name:     "size one",
			text:     "ABC",
			size:     1,
			expected: []string{"A", "B", "C"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := SafeSplitBySize(tc.text, tc.size)

			if len(result) != len(tc.expected) {
				t.Errorf("SafeSplitBySize(%q, %d) returned %d chunks, expected %d",
					tc.text, tc.size, len(result), len(tc.expected))
				return
			}

			for i, chunk := range result {
				if chunk != tc.expected[i] {
					t.Errorf("chunk %d: got %q, expected %q", i, chunk, tc.expected[i])
				}

				// Verify each chunk is valid UTF-8.
				// 验证每块均为有效 UTF-8。
				if !utf8.ValidString(chunk) {
					t.Errorf("chunk %d contains invalid UTF-8: %q", i, chunk)
				}

				// Verify chunk size is within limits.
				// 验证块大小未超限。
				charCount := utf8.RuneCountInString(chunk)
				if tc.size > 0 && charCount > tc.size {
					t.Errorf("chunk %d exceeds size limit: %d > %d", i, charCount, tc.size)
				}
			}
		})
	}
}

// TestSafeSplitBySeparator tests the SafeSplitBySeparator function.
// 测试按分隔符安全切分。
func TestSafeSplitBySeparator(t *testing.T) {
	testCases := []struct {
		name      string   `desc:"测试用例名称"`
		text      string   `desc:"文本内容"`
		separator string   `desc:"分隔符"`
		expected  []string `desc:"预期结果"`
	}{
		{
			name:      "empty separator (character split)",
			text:      "人工智能",
			separator: "",
			expected:  []string{"人", "工", "智", "能"},
		},
		{
			name:      "space separator",
			text:      "AI 人工智能",
			separator: " ",
			expected:  []string{"AI", "人工智能"},
		},
		{
			name:      "Chinese punctuation",
			text:      "人工智能。机器学习，深度学习。",
			separator: "。",
			expected:  []string{"人工智能", "机器学习，深度学习", ""},
		},
		{
			name:      "multi-character separator",
			text:      "Hello,World,Test",
			separator: ",",
			expected:  []string{"Hello", "World", "Test"},
		},
		{
			name:      "no separator in text",
			text:      "HelloWorld",
			separator: ",",
			expected:  []string{"HelloWorld"},
		},
		{
			name:      "empty text",
			text:      "",
			separator: ",",
			expected:  []string{""},
		},
		{
			name:      "separator at start",
			text:      ",HelloWorld",
			separator: ",",
			expected:  []string{"", "HelloWorld"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := SafeSplitBySeparator(tc.text, tc.separator)

			if len(result) != len(tc.expected) {
				t.Errorf("SafeSplitBySeparator(%q, %q) returned %d parts, expected %d",
					tc.text, tc.separator, len(result), len(tc.expected))
				return
			}

			for i, part := range result {
				if part != tc.expected[i] {
					t.Errorf("part %d: got %q, expected %q", i, part, tc.expected[i])
				}

				// Verify each part is valid UTF-8.
				// 验证各部分均为有效 UTF-8。
				if !utf8.ValidString(part) {
					t.Errorf("part %d contains invalid UTF-8: %q", i, part)
				}
			}
		})
	}
}

// TestSafeSubstring tests the SafeSubstring function.
// 测试安全提取子串。
func TestSafeSubstring(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		start    int    `desc:"起始位置"`
		end      int    `desc:"结束位置"`
		expected string `desc:"预期结果"`
	}{
		{
			name:     "ASCII substring",
			text:     "Hello World",
			start:    0,
			end:      5,
			expected: "Hello",
		},
		{
			name:     "Chinese substring",
			text:     "人工智能机器学习",
			start:    2,
			end:      4,
			expected: "智能",
		},
		{
			name:     "mixed text substring",
			text:     "AI人工智能",
			start:    0,
			end:      3,
			expected: "AI人",
		},
		{
			name:     "invalid range",
			text:     "Hello",
			start:    5,
			end:      3,
			expected: "",
		},
		{
			name:     "negative start",
			text:     "Hello",
			start:    -1,
			end:      3,
			expected: "",
		},
		{
			name:     "start equals end",
			text:     "Hello",
			start:    2,
			end:      2,
			expected: "",
		},
		{
			name:     "full range",
			text:     "Hello",
			start:    0,
			end:      5,
			expected: "Hello",
		},
		{
			name:     "end beyond text",
			text:     "Hello",
			start:    1,
			end:      100,
			expected: "ello",
		},
		{
			name:     "start at text length",
			text:     "Hello",
			start:    5,
			end:      10,
			expected: "",
		},
		{
			name:     "Chinese substring full",
			text:     "中文",
			start:    0,
			end:      2,
			expected: "中文",
		},
		{
			name:     "single character",
			text:     "中",
			start:    0,
			end:      1,
			expected: "中",
		},
		{
			name:     "middle of Chinese",
			text:     "中国人",
			start:    1,
			end:      2,
			expected: "国",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := SafeSubstring(tc.text, tc.start, tc.end)

			if result != tc.expected {
				t.Errorf("SafeSubstring(%q, %d, %d) = %q, expected %q",
					tc.text, tc.start, tc.end, result, tc.expected)
			}

			// Verify result is valid UTF-8.
			// 验证结果是有效 UTF-8。
			if result != "" && !utf8.ValidString(result) {
				t.Errorf("result contains invalid UTF-8: %q", result)
			}
		})
	}
}

// TestSafeOverlap tests the SafeOverlap function.
// 测试安全提取重叠文本。
func TestSafeOverlap(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		n        int    `desc:"数量参数"`
		expected string `desc:"预期结果"`
	}{
		{
			name:     "ASCII overlap",
			text:     "Hello World",
			n:        5,
			expected: "World",
		},
		{
			name:     "Chinese overlap",
			text:     "人工智能机器学习",
			n:        2,
			expected: "学习",
		},
		{
			name:     "overlap larger than text",
			text:     "Hello",
			n:        10,
			expected: "Hello",
		},
		{
			name:     "zero overlap",
			text:     "Hello World",
			n:        0,
			expected: "",
		},
		{
			name:     "negative overlap",
			text:     "Hello World",
			n:        -5,
			expected: "",
		},
		{
			name:     "overlap equals text length",
			text:     "Hello",
			n:        5,
			expected: "Hello",
		},
		{
			name:     "single character overlap",
			text:     "Hello World",
			n:        1,
			expected: "d",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := SafeOverlap(tc.text, tc.n)

			if result != tc.expected {
				t.Errorf("SafeOverlap(%q, %d) = %q, expected %q",
					tc.text, tc.n, result, tc.expected)
			}

			// Verify result is valid UTF-8.
			// 验证结果是有效 UTF-8。
			if result != "" && !utf8.ValidString(result) {
				t.Errorf("result contains invalid UTF-8: %q", result)
			}
		})
	}
}

// TestValidateUTF8 tests the ValidateUTF8 function.
// 测试 UTF-8 校验与清理。
func TestValidateUTF8(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		expected string `desc:"预期结果"`
		valid    bool   `desc:"是否有效"`
	}{
		{
			name:     "valid UTF-8",
			text:     "Hello 世界",
			expected: "Hello 世界",
			valid:    true,
		},
		{
			name:     "invalid UTF-8",
			text:     "Hello" + string([]byte{0xFF, 0xFE}) + "World",
			expected: "HelloWorld",
			valid:    false,
		},
		{
			name:     "empty string",
			text:     "",
			expected: "",
			valid:    true,
		},
		{
			name:     "multiple invalid bytes",
			text:     string([]byte{0xFF, 0xFF, 0xFE}),
			expected: "",
			valid:    false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := ValidateUTF8(tc.text)

			if result != tc.expected {
				t.Errorf("ValidateUTF8(%q) = %q, expected %q",
					tc.text, result, tc.expected)
			}

			// Verify result is valid UTF-8.
			// 验证结果是有效 UTF-8。
			if !utf8.ValidString(result) {
				t.Errorf("result is not valid UTF-8: %q", result)
			}

			// Verify IsValidUTF8 function.
			// 验证 UTF-8 有效性判断。
			if IsValidUTF8(tc.text) != tc.valid {
				t.Errorf("IsValidUTF8(%q) = %v, expected %v",
					tc.text, IsValidUTF8(tc.text), tc.valid)
			}
		})
	}
}

// TestRuneCount tests the RuneCount function.
// 测试字符计数。
func TestRuneCount(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		expected int    `desc:"预期结果"`
	}{
		{
			name:     "ASCII text",
			text:     "Hello",
			expected: 5,
		},
		{
			name:     "Chinese text",
			text:     "人工智能",
			expected: 4,
		},
		{
			name:     "mixed text",
			text:     "AI人工智能",
			expected: 6,
		},
		{
			name:     "empty string",
			text:     "",
			expected: 0,
		},
		{
			name:     "emoji characters",
			text:     "😀😁😂",
			expected: 3,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := RuneCount(tc.text)

			if result != tc.expected {
				t.Errorf("RuneCount(%q) = %d, expected %d",
					tc.text, result, tc.expected)
			}

			// Verify against standard library.
			// 与标准库结果对照。
			expected := utf8.RuneCountInString(tc.text)
			if result != expected {
				t.Errorf("RuneCount(%q) = %d, but utf8.RuneCountInString = %d",
					tc.text, result, expected)
			}
		})
	}
}

// TestCharToBytePos tests the charToBytePos helper function.
// 测试字符位置到字节位置的换算。
func TestCharToBytePos(t *testing.T) {
	testCases := []struct {
		name        string `desc:"测试用例名称"`
		text        string `desc:"文本内容"`
		charPos     int    `desc:"字符位置"`
		expectedMin int    `desc:"预期下限"`
		expectedMax int    `desc:"预期上限"`
	}{
		{
			name:        "ASCII at position 0",
			text:        "Hello",
			charPos:     0,
			expectedMin: 0,
			expectedMax: 0,
		},
		{
			name:        "ASCII at position 5",
			text:        "Hello",
			charPos:     5,
			expectedMin: 5,
			expectedMax: 5,
		},
		{
			name:        "Chinese at position 0",
			text:        "人工智能",
			charPos:     0,
			expectedMin: 0,
			expectedMax: 0,
		},
		{
			name:        "Chinese at position 2",
			text:        "人工智能",
			charPos:     2,
			expectedMin: 6,
			expectedMax: 6,
		},
		{
			name:        "negative position",
			text:        "Hello",
			charPos:     -1,
			expectedMin: -1,
			expectedMax: -1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := charToBytePos(tc.text, tc.charPos)

			if result < tc.expectedMin || result > tc.expectedMax {
				t.Errorf("charToBytePos(%q, %d) = %d, expected in range [%d, %d]",
					tc.text, tc.charPos, result, tc.expectedMin, tc.expectedMax)
			}
		})
	}
}

// TestIsValidUTF8Boundary tests the isValidUTF8Boundary helper function.
// 测试 UTF-8 边界判断。
func TestIsValidUTF8Boundary(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		pos      int    `desc:"当前位置"`
		expected bool   `desc:"预期结果"`
	}{
		{
			name:     "position 0",
			text:     "Hello",
			pos:      0,
			expected: true,
		},
		{
			name:     "ASCII character boundary",
			text:     "Hello",
			pos:      1,
			expected: true,
		},
		{
			name:     "text length",
			text:     "Hello",
			pos:      5,
			expected: true,
		},
		{
			name:     "negative position",
			text:     "Hello",
			pos:      -1,
			expected: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := isValidUTF8Boundary(tc.text, tc.pos)

			if result != tc.expected {
				t.Errorf("isValidUTF8Boundary(%q, %d) = %v, expected %v",
					tc.text, tc.pos, result, tc.expected)
			}
		})
	}
}

// TestFindSafeSplitPoint tests the findSafeSplitPoint helper function.
// 测试安全切分点查找。
func TestFindSafeSplitPoint(t *testing.T) {
	testCases := []struct {
		name            string `desc:"测试用例名称"`
		text            string `desc:"文本内容"`
		targetPos       int    `desc:"目标位置"`
		expectedAtLeast int    `desc:"预期下限"`
		expectedAtMost  int    `desc:"预期上限"`
	}{
		{
			name:            "position 0",
			text:            "Hello",
			targetPos:       0,
			expectedAtLeast: 0,
			expectedAtMost:  0,
		},
		{
			name:            "position in middle",
			text:            "Hello",
			targetPos:       2,
			expectedAtLeast: 0,
			expectedAtMost:  5,
		},
		{
			name:            "position at end",
			text:            "Hello",
			targetPos:       5,
			expectedAtLeast: 5,
			expectedAtMost:  5,
		},
		{
			name:            "position beyond end",
			text:            "Hello",
			targetPos:       100,
			expectedAtLeast: 5,
			expectedAtMost:  5,
		},
		{
			name:            "Chinese text",
			text:            "人工智能",
			targetPos:       3,
			expectedAtLeast: 0,
			expectedAtMost:  12,
		},
		{
			name:            "single byte position",
			text:            "A",
			targetPos:       1,
			expectedAtLeast: 1,
			expectedAtMost:  1,
		},
		{
			name:            "multibyte position",
			text:            "中",
			targetPos:       1,
			expectedAtLeast: 0,
			expectedAtMost:  3,
		},
		{
			name:            "large position",
			text:            "Hello",
			targetPos:       1000,
			expectedAtLeast: 5,
			expectedAtMost:  5,
		},
		{
			name:            "empty string",
			text:            "",
			targetPos:       5,
			expectedAtLeast: 0,
			expectedAtMost:  0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := findSafeSplitPoint(tc.text, tc.targetPos)

			if result < tc.expectedAtLeast || result > tc.expectedAtMost {
				t.Errorf("findSafeSplitPoint(%q, %d) = %d, expected in range [%d, %d]",
					tc.text, tc.targetPos, result, tc.expectedAtLeast, tc.expectedAtMost)
			}

			// Verify the result is a valid split point
			// 验证结果是有效切分点。
			if result > 0 && result < len(tc.text) {
				if !isValidUTF8Boundary(tc.text, result) {
					t.Errorf("result %d is not a valid UTF-8 boundary in %q", result, tc.text)
				}
			}
		})
	}
}

// TestSplitByRunes tests the splitByRunes helper function.
// 测试按字符拆分。
func TestSplitByRunes(t *testing.T) {
	testCases := []struct {
		name     string   `desc:"测试用例名称"`
		text     string   `desc:"文本内容"`
		expected []string `desc:"预期结果"`
	}{
		{
			name:     "ASCII text",
			text:     "ABC",
			expected: []string{"A", "B", "C"},
		},
		{
			name:     "Chinese text",
			text:     "人工智",
			expected: []string{"人", "工", "智"},
		},
		{
			name:     "mixed text",
			text:     "A人B",
			expected: []string{"A", "人", "B"},
		},
		{
			name:     "empty string",
			text:     "",
			expected: []string{},
		},
		{
			name:     "Chinese text with multiple characters",
			text:     "中国人",
			expected: []string{"中", "国", "人"},
		},
		{
			name:     "single character",
			text:     "中",
			expected: []string{"中"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := splitByRunes(tc.text)

			if len(result) != len(tc.expected) {
				t.Errorf("splitByRunes(%q) returned %d runes, expected %d",
					tc.text, len(result), len(tc.expected))
				return
			}

			for i, rune := range result {
				if rune != tc.expected[i] {
					t.Errorf("rune %d: got %q, expected %q", i, rune, tc.expected[i])
				}
			}
		})
	}
}

// BenchmarkSafeSplit benchmarks the SafeSplit function.
// 评估安全切分性能。
func BenchmarkSafeSplit(b *testing.B) {
	text := "人工智能机器学习深度学习神经网络自然语言处理计算机视觉"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SafeSplit(text, len(text)/2)
	}
}

// BenchmarkSafeSplitBySize benchmarks the SafeSplitBySize function.
// 评估按大小安全分块的性能。
func BenchmarkSafeSplitBySize(b *testing.B) {
	text := strings.Repeat("人工智能机器学习深度学习神经网络", 100)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SafeSplitBySize(text, 50)
	}
}

// TestIsValidUTF8 tests the IsValidUTF8 exported function.
// 测试公开的 UTF-8 有效性判断函数。
func TestIsValidUTF8Exported(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		expected bool   `desc:"预期结果"`
	}{
		{
			name:     "valid UTF-8",
			text:     "Hello 世界",
			expected: true,
		},
		{
			name:     "invalid UTF-8",
			text:     "Hello" + string([]byte{0xFF, 0xFE}) + "World",
			expected: false,
		},
		{
			name:     "empty string",
			text:     "",
			expected: true,
		},
		{
			name:     "Chinese characters",
			text:     "人工智能",
			expected: true,
		},
		{
			name:     "emoji",
			text:     "😀😁😂",
			expected: true,
		},
		{
			name:     "mixed valid UTF-8",
			text:     "Hello世界Test",
			expected: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := IsValidUTF8(tc.text)
			if result != tc.expected {
				t.Errorf("IsValidUTF8(%q) = %v, expected %v",
					tc.text, result, tc.expected)
			}
		})
	}
}

// TestSafeSplitEdgeCases tests additional edge cases for SafeSplit.
// 补充测试安全切分的边界情况。
func TestSafeSplitEdgeCases(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		text     string `desc:"文本内容"`
		pos      int    `desc:"当前位置"`
		leftLen  int    `desc:"左侧长度"`
		rightLen int    `desc:"右侧长度"`
	}{
		{
			name:     "split at each character",
			text:     "ABC",
			pos:      1,
			leftLen:  1,
			rightLen: 2,
		},
		{
			name:     "Chinese characters split",
			text:     "中文测试",
			pos:      2,
			leftLen:  2,
			rightLen: 2,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			left, right := SafeSplit(tc.text, tc.pos)

			if len([]rune(left)) != tc.leftLen {
				t.Errorf("SafeSplit left part length = %d, expected %d",
					len([]rune(left)), tc.leftLen)
			}

			if len([]rune(right)) != tc.rightLen {
				t.Errorf("SafeSplit right part length = %d, expected %d",
					len([]rune(right)), tc.rightLen)
			}

			// Verify UTF-8 validity
			// 检查 UTF-8 编码是否有效。
			if !utf8.ValidString(left) || !utf8.ValidString(right) {
				t.Errorf("SafeSplit result contains invalid UTF-8")
			}
		})
	}
}

// TestSafeSplitBySizeEdgeCases tests additional edge cases for SafeSplitBySize.
// 补充测试按大小分块的边界情况。
func TestSafeSplitBySizeEdgeCases(t *testing.T) {
	testCases := []struct {
		name          string `desc:"测试用例名称"`
		text          string `desc:"文本内容"`
		size          int    `desc:"大小"`
		expectedCount int    `desc:"预期数量"`
	}{
		{
			name:          "very small text",
			text:          "A",
			size:          1,
			expectedCount: 1,
		},
		{
			name:          "size larger than text",
			text:          "AB",
			size:          1000,
			expectedCount: 1,
		},
		{
			name:          "emoji text",
			text:          "😀😁😂😃",
			size:          2,
			expectedCount: 2,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := SafeSplitBySize(tc.text, tc.size)

			if len(result) != tc.expectedCount {
				t.Errorf("SafeSplitBySize returned %d chunks, expected %d",
					len(result), tc.expectedCount)
			}

			// Verify all chunks are valid UTF-8
			// 验证所有分块均为有效 UTF-8。
			for i, chunk := range result {
				if !utf8.ValidString(chunk) {
					t.Errorf("chunk %d contains invalid UTF-8", i)
				}
			}
		})
	}
}

// TestCharToBytePosBoundary tests charToBytePos at character boundaries.
// 测试字符边界处的字节位置换算。
func TestCharToBytePosBoundary(t *testing.T) {
	testCases := []struct {
		name    string `desc:"测试用例名称"`
		text    string `desc:"文本内容"`
		charPos int    `desc:"字符位置"`
		verify  bool   `desc:"验证函数"`
	}{
		{
			name:    "multibyte at boundary 1",
			text:    "中",
			charPos: 1,
			verify:  true,
		},
		{
			name:    "multibyte at boundary 2",
			text:    "中国",
			charPos: 1,
			verify:  true,
		},
		{
			name:    "mixed multibyte",
			text:    "aB中c",
			charPos: 3,
			verify:  true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := charToBytePos(tc.text, tc.charPos)

			if result < 0 && result != -1 {
				t.Errorf("charToBytePos returned invalid result: %d", result)
			}

			if result >= 0 && result > len(tc.text) {
				t.Errorf("charToBytePos returned %d, but text length is %d",
					result, len(tc.text))
			}
		})
	}
}
