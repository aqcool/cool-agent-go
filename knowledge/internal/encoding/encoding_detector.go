// Package encoding provides encoding detection and conversion utilities for knowledge management.
// 提供知识库文本编码检测与转换工具。
package encoding

import (
	"bytes"
	"fmt"
	"io"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

// Encoding represents the detected text encoding.
// 表示检测到的文本编码。
type Encoding string

// Encoding constants.
// 编码常量。
const (
	EncodingUTF8     Encoding = "UTF-8"
	EncodingGBK      Encoding = "GBK"
	EncodingGB18030  Encoding = "GB18030"
	EncodingBig5     Encoding = "Big5"
	EncodingShiftJIS Encoding = "Shift_JIS"
	EncodingEUCJP    Encoding = "EUC-JP"
	EncodingEUCKR    Encoding = "EUC-KR"
	EncodingISO8859  Encoding = "ISO-8859"
	EncodingWindows  Encoding = "Windows-1252"
	EncodingUnknown  Encoding = "Unknown"
)

// Info contains information about detected text encoding.
// 保存文本编码检测信息。
type Info struct {
	Encoding    Encoding `desc:"字符编码"`
	Confidence  float64  `desc:"识别置信度"`
	IsValid     bool     `desc:"是否有效"`
	Description string   `desc:"描述信息"`
}

// DetectEncoding automatically detects the encoding of the given text.
// Returns encoding information with confidence level.
// 自动检测文本编码并返回编码信息及置信度。
func DetectEncoding(text string) Info {
	if text == "" {
		return Info{
			Encoding:    EncodingUTF8,
			Confidence:  1.0,
			IsValid:     true,
			Description: "Empty text, defaulting to UTF-8",
		}
	}

	// First, check if it's valid UTF-8.
	// 先检查 UTF-8 是否有效。
	if utf8.ValidString(text) {
		// Additional UTF-8 validation: check for common UTF-8 patterns.
		// 进一步检查常见 UTF-8 特征。
		confidence := calculateUTF8Confidence(text)
		return Info{
			Encoding:    EncodingUTF8,
			Confidence:  confidence,
			IsValid:     true,
			Description: "Valid UTF-8 text",
		}
	}

	// Try to detect other encodings.
	// 尝试检测其他编码。
	detected := detectNonUTF8Encoding(text)
	return detected
}

// SmartProcessText intelligently processes text based on detected encoding.
// If UTF-8 is detected, it applies UTF-8 safe processing.
// If other encoding is detected, it converts to UTF-8.
// Returns the processed text and encoding information.
// 根据检测结果安全处理 UTF-8 文本，或将其他编码转为 UTF-8，返回处理后的文本和编码信息。
func SmartProcessText(text string) (string, Info) {
	info := DetectEncoding(text)

	switch info.Encoding {
	case EncodingUTF8:
		if info.IsValid {
			// Already UTF-8, just clean and validate.
			// 已是 UTF-8，只需清理并校验。
			cleaned := ValidateUTF8(text)
			return cleaned, info
		}
		// Invalid UTF-8, try to convert from detected encoding.
		// UTF-8 无效，尝试按检测到的编码转换。
		fallthrough

	default:
		// Try to convert from detected encoding to UTF-8.
		// 尝试将检测到的编码转为 UTF-8。
		converted, err := convertToUTF8(text, info.Encoding)
		if err != nil {
			// Conversion failed, return original with error info.
			// 转换失败，返回原文及错误信息。
			info.IsValid = false
			info.Description = "Failed to convert to UTF-8: " + err.Error()
			return text, info
		}

		// Successfully converted.
		// 转换成功。
		info.Encoding = EncodingUTF8
		info.IsValid = true
		// Slightly lower confidence due to conversion
		// 转换后略微降低置信度。
		info.Confidence = 0.9
		info.Description = "Converted from " + string(info.Encoding) + " to UTF-8"
		return converted, info
	}
}

// IsUTF8Safe checks if the text can be safely processed as UTF-8.
// Returns true if the text is valid UTF-8 with high confidence.
// 仅当文本是有效 UTF-8 且置信度较高时，才认为可安全处理。
func IsUTF8Safe(text string) bool {
	info := DetectEncoding(text)
	return info.Encoding == EncodingUTF8 && info.IsValid && info.Confidence > 0.8
}

// calculateUTF8Confidence calculates confidence level for UTF-8 detection.
// 计算 UTF-8 检测置信度。
func calculateUTF8Confidence(text string) float64 {
	if !utf8.ValidString(text) {
		return 0.0
	}

	// Base confidence for valid UTF-8.
	// 有效 UTF-8 的基础置信度。
	confidence := 0.85

	// Check for common UTF-8 patterns.
	// 检查常见 UTF-8 特征。
	runes := []rune(text)

	// Bonus for having multi-byte characters (typical in UTF-8).
	// 包含多字节字符时提高置信度。
	hasMultiByte := false
	for _, r := range runes {
		if r > 127 {
			hasMultiByte = true
			break
		}
	}
	if hasMultiByte {
		confidence += 0.1
	}

	// Bonus for having CJK characters (strong UTF-8 indicator).
	// 中日韩字符是较强的 UTF-8 特征，提高置信度。
	hasCJK := false
	for _, r := range runes {
		// CJK Unified Ideographs
		// 中日韩统一表意文字。
		if (r >= 0x4E00 && r <= 0x9FFF) ||
			// Hiragana
			// 平假名。
			(r >= 0x3040 && r <= 0x309F) ||
			// Katakana
			// 片假名。
			(r >= 0x30A0 && r <= 0x30FF) ||
			// Hangul Syllables
			// 韩文音节。
			(r >= 0xAC00 && r <= 0xD7AF) {
			hasCJK = true
			break
		}
	}
	if hasCJK {
		confidence += 0.05
	}

	// Ensure confidence doesn't exceed 1.0.
	// 置信度最高为 1.0。
	if confidence > 1.0 {
		confidence = 1.0
	}

	return confidence
}

// detectNonUTF8Encoding attempts to detect non-UTF-8 encodings.
// 尝试识别非 UTF-8 编码。
func detectNonUTF8Encoding(text string) Info {
	// Try common encodings based on byte patterns.
	// 根据字节特征匹配常用编码。
	bytes := []byte(text)

	// Check for GBK/GB18030 patterns (common in Chinese text).
	// 检查中文常用的 GBK 或 GB18030 特征。
	if isLikelyGBK(bytes) {
		return Info{
			Encoding:    EncodingGBK,
			Confidence:  0.7,
			IsValid:     false,
			Description: "Likely GBK/GB18030 encoding based on byte patterns",
		}
	}

	// Check for Big5 patterns (Traditional Chinese).
	// 检查繁体中文 Big5 编码特征。
	if isLikelyBig5(bytes) {
		return Info{
			Encoding:    EncodingBig5,
			Confidence:  0.7,
			IsValid:     false,
			Description: "Likely Big5 encoding based on byte patterns",
		}
	}

	// Check for Shift_JIS patterns (Japanese).
	// 检查日文 Shift_JIS 编码特征。
	if isLikelyShiftJIS(bytes) {
		return Info{
			Encoding:    EncodingShiftJIS,
			Confidence:  0.7,
			IsValid:     false,
			Description: "Likely Shift_JIS encoding based on byte patterns",
		}
	}

	// Check for EUC-KR patterns (Korean).
	// 检查韩文 EUC-KR 编码特征。
	if isLikelyEUCKR(bytes) {
		return Info{
			Encoding:    EncodingEUCKR,
			Confidence:  0.7,
			IsValid:     false,
			Description: "Likely EUC-KR encoding based on byte patterns",
		}
	}

	// Default to unknown encoding.
	// 默认标记为未知编码。
	return Info{
		Encoding:    EncodingUnknown,
		Confidence:  0.3,
		IsValid:     false,
		Description: "Unknown encoding, unable to detect",
	}
}

// isLikelyGBK checks if byte pattern suggests GBK encoding.
// 根据字节特征判断是否可能为 GBK。
func isLikelyGBK(bytes []byte) bool {
	// Need at least 2 bytes to form a valid GBK character.
	// 一个 GBK 双字节字符至少需要两个字节。
	if len(bytes) < 2 {
		return false
	}

	// Count valid GBK patterns.
	// 统计有效 GBK 字节组合。
	validPatterns := 0
	totalPatterns := 0

	for i := 0; i < len(bytes)-1; i++ {
		if bytes[i] >= 0x81 && bytes[i] <= 0xFE {
			totalPatterns++
			next := bytes[i+1]
			if (next >= 0x40 && next <= 0x7E) || (next >= 0x80 && next <= 0xFE) {
				validPatterns++
			}
		}
	}

	// Require at least 2 valid patterns and high success rate.
	// 至少匹配两组且匹配率足够高。
	return totalPatterns >= 2 && validPatterns >= 2 &&
		float64(validPatterns)/float64(totalPatterns) > 0.8
}

// isLikelyBig5 checks if byte pattern suggests Big5 encoding.
// 根据字节特征判断是否可能为 Big5。
func isLikelyBig5(bytes []byte) bool {
	// Need at least 2 bytes to form a valid Big5 character.
	// 一个 Big5 双字节字符至少需要两个字节。
	if len(bytes) < 2 {
		return false
	}

	// Count valid Big5 patterns.
	// 统计有效 Big5 字节组合。
	validPatterns := 0
	totalPatterns := 0

	for i := 0; i < len(bytes)-1; i++ {
		if bytes[i] >= 0xA1 && bytes[i] <= 0xFE {
			totalPatterns++
			next := bytes[i+1]
			if (next >= 0x40 && next <= 0x7E) || (next >= 0xA1 && next <= 0xFE) {
				validPatterns++
			}
		}
	}

	// Require at least 2 valid patterns and high success rate.
	// 至少匹配两组且匹配率足够高。
	return totalPatterns >= 2 && validPatterns >= 2 &&
		float64(validPatterns)/float64(totalPatterns) > 0.8
}

// isLikelyShiftJIS checks if byte pattern suggests Shift_JIS encoding.
// 根据字节特征判断是否可能为 Shift_JIS。
func isLikelyShiftJIS(bytes []byte) bool {
	for i := 0; i < len(bytes); i++ {
		if (bytes[i] >= 0x81 && bytes[i] <= 0x9F) || (bytes[i] >= 0xE0 && bytes[i] <= 0xEF) {
			if i+1 < len(bytes) {
				next := bytes[i+1]
				if (next >= 0x40 && next <= 0x7E) || (next >= 0x80 && next <= 0xFC) {
					return true
				}
			}
		}
	}
	return false
}

// isLikelyEUCKR checks if byte pattern suggests EUC-KR encoding.
// 根据字节特征判断是否可能为 EUC-KR。
func isLikelyEUCKR(bytes []byte) bool {
	for i := 0; i < len(bytes); i++ {
		if bytes[i] >= 0xA1 && bytes[i] <= 0xFE {
			if i+1 < len(bytes) {
				next := bytes[i+1]
				if next >= 0xA1 && next <= 0xFE {
					return true
				}
			}
		}
	}
	return false
}

// convertToUTF8 converts text from the specified encoding to UTF-8.
// 将指定编码的文本转为 UTF-8。
func convertToUTF8(text string, fromEncoding Encoding) (string, error) {
	var enc encoding.Encoding

	switch fromEncoding {
	case EncodingGBK, EncodingGB18030:
		enc = simplifiedchinese.GBK
	case EncodingBig5:
		enc = traditionalchinese.Big5
	case EncodingShiftJIS:
		enc = japanese.ShiftJIS
	case EncodingEUCJP:
		enc = japanese.EUCJP
	case EncodingEUCKR:
		enc = korean.EUCKR
	case EncodingISO8859:
		enc = charmap.ISO8859_1
	case EncodingWindows:
		enc = charmap.Windows1252
	default:
		return text, fmt.Errorf("unsupported encoding: %s", fromEncoding)
	}

	// Convert to UTF-8.
	// 转为 UTF-8。
	reader := transform.NewReader(bytes.NewReader([]byte(text)), enc.NewDecoder())
	converted, err := io.ReadAll(reader)
	if err != nil {
		return text, fmt.Errorf("failed to convert from %s: %w", fromEncoding, err)
	}

	return string(converted), nil
}
