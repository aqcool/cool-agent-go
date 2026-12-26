package encoding

import (
	"testing"
)

// TestDetectEncoding tests the encoding detection functionality.
// 测试编码检测。
func TestDetectEncoding(t *testing.T) {
	testCases := []struct {
		name     string   `desc:"测试用例名称"`
		text     string   `desc:"文本内容"`
		expected Encoding `desc:"预期结果"`
		valid    bool     `desc:"是否有效"`
	}{
		{
			name:     "empty string",
			text:     "",
			expected: EncodingUTF8,
			valid:    true,
		},
		{
			name:     "pure ASCII",
			text:     "Hello World",
			expected: EncodingUTF8,
			valid:    true,
		},
		{
			name:     "Chinese UTF-8",
			text:     "人工智能机器学习",
			expected: EncodingUTF8,
			valid:    true,
		},
		{
			name:     "mixed UTF-8",
			text:     "Hello 世界 World",
			expected: EncodingUTF8,
			valid:    true,
		},
		{
			name:     "invalid UTF-8",
			text:     "Hello" + string([]byte{0xFF, 0xFE}) + "World",
			expected: EncodingUnknown,
			valid:    false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			info := DetectEncoding(tc.text)

			if info.Encoding != tc.expected {
				t.Errorf("DetectEncoding(%q) = %s, expected %s",
					tc.text, info.Encoding, tc.expected)
			}

			if info.IsValid != tc.valid {
				t.Errorf("DetectEncoding(%q) valid = %v, expected %v",
					tc.text, info.IsValid, tc.valid)
			}

			// Verify confidence is reasonable
			// 验证置信度是否合理。
			if info.Confidence < 0.0 || info.Confidence > 1.0 {
				t.Errorf("DetectEncoding(%q) confidence = %f, should be between 0.0 and 1.0",
					tc.text, info.Confidence)
			}
		})
	}
}

// TestSmartProcessText tests the smart text processing functionality.
// 测试自动识别编码并处理文本。
func TestSmartProcessText(t *testing.T) {
	testCases := []struct {
		name           string   `desc:"测试用例名称"`
		text           string   `desc:"文本内容"`
		expectValid    bool     `desc:"预期是否有效"`
		expectEncoding Encoding `desc:"预期编码"`
	}{
		{
			name:           "valid UTF-8",
			text:           "Hello 世界",
			expectValid:    true,
			expectEncoding: EncodingUTF8,
		},
		{
			name:           "empty string",
			text:           "",
			expectValid:    true,
			expectEncoding: EncodingUTF8,
		},
		{
			name:           "ASCII only",
			text:           "Hello World",
			expectValid:    true,
			expectEncoding: EncodingUTF8,
		},
		{
			name:           "pure Chinese",
			text:           "中文测试文本",
			expectValid:    true,
			expectEncoding: EncodingUTF8,
		},
		{
			name:           "mixed scripts",
			text:           "Test中文123テスト",
			expectValid:    true,
			expectEncoding: EncodingUTF8,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			processed, info := SmartProcessText(tc.text)

			// Verify the processed text is not empty (unless input was empty)
			// 输入非空时验证输出也非空。
			if tc.text != "" && processed == "" {
				t.Errorf("SmartProcessText(%q) returned empty processed text", tc.text)
			}

			// Verify encoding info
			// 验证编码信息。
			if info.Encoding != tc.expectEncoding {
				t.Errorf("SmartProcessText(%q) encoding = %s, expected %s",
					tc.text, info.Encoding, tc.expectEncoding)
			}

			if info.IsValid != tc.expectValid {
				t.Errorf("SmartProcessText(%q) valid = %v, expected %v",
					tc.text, info.IsValid, tc.expectValid)
			}

			// Verify the processed text is valid UTF-8
			// 验证处理后的文本是有效 UTF-8。
			if !IsValidUTF8(processed) {
				t.Errorf("SmartProcessText(%q) returned invalid UTF-8: %q", tc.text, processed)
			}
		})
	}
}

// TestIsUTF8Safe tests the UTF-8 safety check.
// 测试 UTF-8 安全性检查。
func TestIsUTF8Safe(t *testing.T) {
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
			name:     "empty string",
			text:     "",
			expected: true,
		},
		{
			name:     "pure ASCII",
			text:     "Hello World",
			expected: true,
		},
		{
			name:     "invalid UTF-8",
			text:     "Hello" + string([]byte{0xFF, 0xFE}) + "World",
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := IsUTF8Safe(tc.text)

			if result != tc.expected {
				t.Errorf("IsUTF8Safe(%q) = %v, expected %v",
					tc.text, result, tc.expected)
			}
		})
	}
}

// TestEncodingPatternsEmpty tests encoding pattern detection with empty bytes.
// 测试空字节序列的编码检测。
func TestEncodingPatternsEmpty(t *testing.T) {
	emptyBytes := []byte{}

	if isLikelyGBK(emptyBytes) {
		t.Error("isLikelyGBK returned true for empty bytes")
	}
	if isLikelyBig5(emptyBytes) {
		t.Error("isLikelyBig5 returned true for empty bytes")
	}
	if isLikelyShiftJIS(emptyBytes) {
		t.Error("isLikelyShiftJIS returned true for empty bytes")
	}
	if isLikelyEUCKR(emptyBytes) {
		t.Error("isLikelyEUCKR returned true for empty bytes")
	}
}

// TestIsLikelyGBKPattern tests the GBK pattern detection.
// 测试 GBK 特征识别。
func TestIsLikelyGBKPattern(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		bytes    []byte `desc:"字节数据"`
		expected bool   `desc:"预期结果"`
	}{
		{
			name:     "empty",
			bytes:    []byte{},
			expected: false,
		},
		{
			name:     "single byte",
			bytes:    []byte{0x81},
			expected: false,
		},
		{
			name:     "GBK pattern with valid continuation",
			bytes:    []byte{0x81, 0x40, 0x82, 0x44},
			expected: true,
		},
		{
			name:     "low confidence GBK pattern",
			bytes:    []byte{0x81, 0x20, 0x82, 0x21},
			expected: false,
		},
		{
			name:     "one valid pattern",
			bytes:    []byte{0x81, 0x40},
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := isLikelyGBK(tc.bytes)
			if result != tc.expected {
				t.Errorf("isLikelyGBK(%v) = %v, expected %v", tc.bytes, result, tc.expected)
			}
		})
	}
}

// TestIsLikelyBig5Pattern tests the Big5 pattern detection.
// 测试 Big5 特征识别。
func TestIsLikelyBig5Pattern(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		bytes    []byte `desc:"字节数据"`
		expected bool   `desc:"预期结果"`
	}{
		{
			name:     "empty",
			bytes:    []byte{},
			expected: false,
		},
		{
			name:     "single byte",
			bytes:    []byte{0xA1},
			expected: false,
		},
		{
			name:     "Big5 pattern with valid continuation",
			bytes:    []byte{0xA1, 0x40, 0xA2, 0x44},
			expected: true,
		},
		{
			name:     "Big5 with A1 range",
			bytes:    []byte{0xA1, 0xA1, 0xA2, 0xA2},
			expected: true,
		},
		{
			name:     "low confidence Big5 pattern",
			bytes:    []byte{0xA1, 0x20, 0xA2, 0x21},
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := isLikelyBig5(tc.bytes)
			if result != tc.expected {
				t.Errorf("isLikelyBig5(%v) = %v, expected %v", tc.bytes, result, tc.expected)
			}
		})
	}
}

// TestIsLikelyShiftJISPattern tests the Shift_JIS pattern detection.
// 测试 Shift_JIS 特征识别。
func TestIsLikelyShiftJISPattern(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		bytes    []byte `desc:"字节数据"`
		expected bool   `desc:"预期结果"`
	}{
		{
			name:     "empty",
			bytes:    []byte{},
			expected: false,
		},
		{
			name:     "Shift_JIS pattern 81-9F range",
			bytes:    []byte{0x81, 0x40},
			expected: true,
		},
		{
			name:     "Shift_JIS pattern E0-EF range",
			bytes:    []byte{0xE0, 0x40},
			expected: true,
		},
		{
			name:     "invalid continuation",
			bytes:    []byte{0x81, 0x20},
			expected: false,
		},
		{
			name:     "single byte",
			bytes:    []byte{0x81},
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := isLikelyShiftJIS(tc.bytes)
			if result != tc.expected {
				t.Errorf("isLikelyShiftJIS(%v) = %v, expected %v", tc.bytes, result, tc.expected)
			}
		})
	}
}

// TestIsLikelyEUCKRPattern tests the EUC-KR pattern detection.
// 测试 EUC-KR 特征识别。
func TestIsLikelyEUCKRPattern(t *testing.T) {
	testCases := []struct {
		name     string `desc:"测试用例名称"`
		bytes    []byte `desc:"字节数据"`
		expected bool   `desc:"预期结果"`
	}{
		{
			name:     "empty",
			bytes:    []byte{},
			expected: false,
		},
		{
			name:     "EUC-KR pattern",
			bytes:    []byte{0xA1, 0xA1},
			expected: true,
		},
		{
			name:     "EUC-KR pattern FE range",
			bytes:    []byte{0xFE, 0xA1},
			expected: true,
		},
		{
			name:     "invalid continuation",
			bytes:    []byte{0xA1, 0x20},
			expected: false,
		},
		{
			name:     "single byte",
			bytes:    []byte{0xA1},
			expected: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := isLikelyEUCKR(tc.bytes)
			if result != tc.expected {
				t.Errorf("isLikelyEUCKR(%v) = %v, expected %v", tc.bytes, result, tc.expected)
			}
		})
	}
}

// TestDetectNonUTF8EncodingDirect tests detectNonUTF8Encoding function directly.
// 直接测试非 UTF-8 编码识别函数。
func TestDetectNonUTF8EncodingDirect(t *testing.T) {
	testCases := []struct {
		name          string   `desc:"测试用例名称"`
		text          string   `desc:"文本内容"`
		expectedType  Encoding `desc:"预期类型"`
		minConfidence float64  `desc:"最低置信度"`
		maxConfidence float64  `desc:"最高置信度"`
	}{
		{
			name:          "ASCII bytes",
			text:          "Hello World",
			expectedType:  EncodingUnknown,
			minConfidence: 0.0,
			maxConfidence: 0.5,
		},
		{
			name:          "empty string",
			text:          "",
			expectedType:  EncodingUnknown,
			minConfidence: 0.0,
			maxConfidence: 0.5,
		},
		{
			name:          "single high byte",
			text:          "\xFF",
			expectedType:  EncodingUnknown,
			minConfidence: 0.0,
			maxConfidence: 0.5,
		},
		{
			name:          "mixed ASCII and high bytes",
			text:          "test\xFF\xFE",
			expectedType:  EncodingUnknown,
			minConfidence: 0.0,
			maxConfidence: 0.5,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			info := detectNonUTF8Encoding(tc.text)
			if info.Encoding != tc.expectedType {
				t.Errorf("detectNonUTF8Encoding(%q) = %s, expected %s", tc.text, info.Encoding, tc.expectedType)
			}
			if info.Confidence < tc.minConfidence || info.Confidence > tc.maxConfidence {
				t.Errorf("confidence %f not in range [%f, %f]", info.Confidence, tc.minConfidence, tc.maxConfidence)
			}
		})
	}
}

// TestConvertToUTF8 tests the convertToUTF8 function.
// 测试转为 UTF-8 的操作。
func TestConvertToUTF8(t *testing.T) {
	testCases := []struct {
		name        string   `desc:"测试用例名称"`
		text        string   `desc:"文本内容"`
		encoding    Encoding `desc:"字符编码"`
		shouldError bool     `desc:"是否预期出错"`
		checkValid  bool     `desc:"是否检查有效性"`
	}{
		{
			name:        "unsupported encoding",
			text:        "test",
			encoding:    EncodingUnknown,
			shouldError: true,
			checkValid:  false,
		},
		{
			name:        "GBK to UTF-8",
			text:        "test",
			encoding:    EncodingGBK,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "Big5 to UTF-8",
			text:        "test",
			encoding:    EncodingBig5,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "Shift_JIS to UTF-8",
			text:        "test",
			encoding:    EncodingShiftJIS,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "EUC-JP to UTF-8",
			text:        "test",
			encoding:    EncodingEUCJP,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "EUC-KR to UTF-8",
			text:        "test",
			encoding:    EncodingEUCKR,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "ISO-8859 to UTF-8",
			text:        "test",
			encoding:    EncodingISO8859,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "Windows-1252 to UTF-8",
			text:        "test",
			encoding:    EncodingWindows,
			shouldError: false,
			checkValid:  true,
		},
		{
			name:        "GB18030 to UTF-8",
			text:        "test",
			encoding:    EncodingGB18030,
			shouldError: false,
			checkValid:  true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := convertToUTF8(tc.text, tc.encoding)

			if tc.shouldError && err == nil {
				t.Errorf("convertToUTF8 expected error but got none")
			}
			if !tc.shouldError && err != nil {
				t.Errorf("convertToUTF8 got unexpected error: %v", err)
			}

			if tc.checkValid && !IsValidUTF8(result) {
				t.Errorf("result is not valid UTF-8: %q", result)
			}
		})
	}
}

// TestCalculateUTF8ConfidenceExtended tests UTF-8 confidence calculation with more cases.
// 补充测试 UTF-8 置信度计算。
func TestCalculateUTF8ConfidenceExtended(t *testing.T) {
	testCases := []struct {
		name        string  `desc:"测试用例名称"`
		text        string  `desc:"文本内容"`
		expectedMin float64 `desc:"预期下限"`
		expectedMax float64 `desc:"预期上限"`
	}{
		{
			name:        "pure ASCII",
			text:        "Hello World",
			expectedMin: 0.8,
			expectedMax: 0.9,
		},
		{
			name:        "with multi-byte",
			text:        "Hello 世界",
			expectedMin: 0.9,
			expectedMax: 1.0,
		},
		{
			name:        "with CJK",
			text:        "人工智能",
			expectedMin: 0.9,
			expectedMax: 1.0,
		},
		{
			name:        "with Hiragana",
			text:        "ひらがな",
			expectedMin: 0.9,
			expectedMax: 1.0,
		},
		{
			name:        "with Katakana",
			text:        "カタカナ",
			expectedMin: 0.9,
			expectedMax: 1.0,
		},
		{
			name:        "with Hangul",
			text:        "한글",
			expectedMin: 0.9,
			expectedMax: 1.0,
		},
		{
			name:        "numbers only",
			text:        "12345",
			expectedMin: 0.8,
			expectedMax: 0.9,
		},
		{
			name:        "special characters",
			text:        "!@#$%^&*()",
			expectedMin: 0.8,
			expectedMax: 0.9,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			confidence := calculateUTF8Confidence(tc.text)

			if confidence < tc.expectedMin || confidence > tc.expectedMax {
				t.Errorf("calculateUTF8Confidence(%q) = %f, expected between %f and %f",
					tc.text, confidence, tc.expectedMin, tc.expectedMax)
			}
		})
	}
}

// TestSmartProcessTextWithInvalidUTF8 tests SmartProcessText with invalid UTF-8.
// 测试如何处理无效 UTF-8。
func TestSmartProcessTextWithInvalidUTF8(t *testing.T) {
	testCases := []struct {
		name        string `desc:"测试用例名称"`
		text        string `desc:"文本内容"`
		expectValid bool   `desc:"预期是否有效"`
	}{
		{
			name:        "valid UTF-8 processing",
			text:        "Hello 世界",
			expectValid: true,
		},
		{
			name:        "empty string",
			text:        "",
			expectValid: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			processed, info := SmartProcessText(tc.text)

			// For valid UTF-8 input, output should be valid UTF-8
			// 有效 UTF-8 输入应产生有效 UTF-8 输出。
			if tc.expectValid && !IsValidUTF8(processed) {
				t.Errorf("SmartProcessText(%q) returned invalid UTF-8: %q", tc.text, processed)
			}

			// Verify the result has encoding info
			// 验证结果包含编码信息。
			if info.Encoding == "" {
				t.Errorf("SmartProcessText(%q) returned empty encoding", tc.text)
			}
		})
	}
}

// BenchmarkDetectEncoding benchmarks the encoding detection performance.
// 评估编码检测性能。
func BenchmarkDetectEncoding(b *testing.B) {
	text := "人工智能机器学习深度学习神经网络自然语言处理计算机视觉"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DetectEncoding(text)
	}
}

// TestDetectNonUTF8Encoding tests non-UTF8 encoding detection based on byte patterns.
// 测试按字节特征识别非 UTF-8 编码。
func TestDetectNonUTF8Encoding(t *testing.T) {
	tests := []struct {
		name             string   `desc:"测试用例名称"`
		bytes            []byte   `desc:"字节数据"`
		expectedEncoding Encoding `desc:"预期编码"`
		minConfidence    float64  `desc:"最低置信度"`
	}{
		{
			name: "GBK pattern - multiple valid sequences",
			// Construct bytes matching GBK pattern: first byte 0x81-0xFE, second byte 0x40-0xFE
			// 构造 GBK 字节组合：首字节为 0x81–0xFE，次字节为 0x40–0xFE。
			bytes:            []byte{0xB0, 0xA1, 0xB3, 0xC9, 0xD6, 0xD0},
			expectedEncoding: EncodingGBK,
			minConfidence:    0.6,
		},
		{
			name: "Big5 pattern - may detect as GBK due to range overlap",
			// Note: Big5 byte ranges overlap with GBK, so GBK detection takes priority
			// This test verifies that multi-byte encoding is detected, not specifically Big5
			// Big5 与 GBK 的范围重叠，优先识别 GBK；这里只验证能识别多字节编码，不限定为 Big5。
			bytes: []byte{0xA1, 0x40, 0xA2, 0x50},
			// GBK has priority in detection
			// 优先检测 GBK。
			expectedEncoding: EncodingGBK,
			minConfidence:    0.6,
		},
		{
			name: "Shift_JIS pattern - specific range",
			// Use Shift_JIS specific range that minimizes GBK false positive
			// 选取不易误判为 GBK 的 Shift_JIS 字节范围。
			// Add 0x00 to break GBK pattern
			// 插入 0x00 打断 GBK 字节组合。
			bytes:            []byte{0x88, 0xEA, 0x00},
			expectedEncoding: EncodingShiftJIS,
			minConfidence:    0.6,
		},
		{
			name: "EUC-KR pattern - both bytes high",
			// EUC-KR: both bytes 0xA1-0xFE
			// EUC-KR 的两个字节均在 0xA1–0xFE 范围内。
			// Add 0x00 to break GBK pattern
			// 插入 0x00 打断 GBK 字节组合。
			bytes:            []byte{0xC7, 0xD1, 0xB1, 0xDB, 0x00},
			expectedEncoding: EncodingEUCKR,
			minConfidence:    0.6,
		},
		{
			name: "Unknown pattern - no valid multi-byte sequences",
			// Bytes that don't match any known pattern
			// 不匹配任何已知特征的字节。
			bytes:            []byte{0x01, 0x02, 0x03, 0x04},
			expectedEncoding: EncodingUnknown,
			minConfidence:    0.0,
		},
		{
			name: "Too short - single high byte",
			// Single byte, can't form multi-byte pattern
			// 单个字节无法组成多字节序列。
			bytes:            []byte{0xB0},
			expectedEncoding: EncodingUnknown,
			minConfidence:    0.0,
		},
		{
			name: "ASCII only - no multi-byte sequences",
			// Pure ASCII should return unknown
			// 纯 ASCII 应返回未知编码。
			bytes:            []byte("Hello World"),
			expectedEncoding: EncodingUnknown,
			minConfidence:    0.0,
		},
		{
			name:             "Empty string",
			bytes:            []byte{},
			expectedEncoding: EncodingUnknown,
			minConfidence:    0.0,
		},
		{
			name: "Incomplete multi-byte sequence",
			// High byte without valid second byte
			// 高位字节后没有有效的第二个字节。
			bytes:            []byte{0x81, 0x20, 0x82, 0x30},
			expectedEncoding: EncodingUnknown,
			minConfidence:    0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := detectNonUTF8Encoding(string(tt.bytes))

			if info.Encoding != tt.expectedEncoding {
				t.Errorf("detectNonUTF8Encoding() encoding = %s, want %s",
					info.Encoding, tt.expectedEncoding)
			}

			if info.Confidence < tt.minConfidence {
				t.Errorf("detectNonUTF8Encoding() confidence = %.2f, want >= %.2f",
					info.Confidence, tt.minConfidence)
			}

			// For non-unknown encodings, IsValid should be false (needs conversion)
			// 此处识别出的已知编码仍需转换，IsValid 应为假。
			if tt.expectedEncoding != EncodingUnknown && info.IsValid {
				t.Errorf("detectNonUTF8Encoding() IsValid = true, expected false for non-UTF8")
			}

			// Description should not be empty
			// 描述不应为空。
			if info.Description == "" {
				t.Error("detectNonUTF8Encoding() returned empty description")
			}
		})
	}
}

// BenchmarkSmartProcessText benchmarks the smart text processing performance.
// 评估自动处理文本的性能。
func BenchmarkSmartProcessText(b *testing.B) {
	text := "人工智能机器学习深度学习神经网络自然语言处理计算机视觉"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SmartProcessText(text)
	}
}
