// Package tesseract provides Tesseract OCR engine implementation.
// 提供 Tesseract OCR 引擎实现。
package tesseract

// options holds internal configuration for Tesseract OCR Extractor.
// 保存 Tesseract 文本提取器的内部配置。
type options struct {
	// e.g., "eng", "chi_sim", "eng+chi_sim"
	// 例如英文、简体中文或两者组合。
	language string `desc:"识别语言"`
	// 0-100, minimum confidence to accept results
	// 接受识别结果的最低置信度，范围为 0–100。
	confidenceThreshold float64 `desc:"置信度阈值"`
	// Tesseract page segmentation mode (0-13)
	// 页面分割模式，范围为 0–13。
	pageSegMode int `desc:"页面分割模式"`
}

// Option configures the Tesseract OCR Extractor.
// 配置 Tesseract 文本提取器。
type Option func(*options)

// WithLanguage sets the OCR language(s).
// Use "+" to combine multiple languages, e.g., "eng+chi_sim" for English and Simplified Chinese.
// 设置识别语言，用加号组合多种语言，例如 eng+chi_sim 表示英文和简体中文。
func WithLanguage(lang string) Option {
	return func(c *options) {
		c.language = lang
	}
}

// WithConfidenceThreshold sets the minimum confidence threshold (0-100).
// Results below this threshold will be rejected.
// 设置最低置信度（0–100），拒绝低于阈值的结果。
func WithConfidenceThreshold(threshold float64) Option {
	return func(c *options) {
		c.confidenceThreshold = threshold
	}
}

// WithPageSegMode sets the Tesseract page segmentation mode (0-13).
// Common modes:
//
//	0 = Orientation and script detection (OSD) only
//	1 = Automatic page segmentation with OSD
//	3 = Fully automatic page segmentation (default)
//	6 = Uniform block of text
//	7 = Treat the image as a single text line
//	11 = Sparse text. Find as much text as possible in no particular order
//
// Invalid modes (< 0 or > 13) will be ignored and default mode (3) will be used.
// 设置页面分割模式（0–13）：0 仅检测方向和文字系统，1 自动分割并检测方向和文字系统，3 全自动，6 单一文本块，7 单行，11 无序稀疏文本。无效值使用默认模式 3。
func WithPageSegMode(mode int) Option {
	return func(c *options) {
		if mode < 0 || mode > 13 {
			// Keep default mode (3) for invalid values
			// 无效值保留默认模式 3。
			return
		}
		c.pageSegMode = mode
	}
}
