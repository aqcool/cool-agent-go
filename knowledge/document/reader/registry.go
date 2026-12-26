// Package reader defines the interface for document readers.
// reader 包定义文档读取器接口。
package reader

import (
	"strings"
	"sync"
)

// Builder is a function that creates a new Reader instance with options.
// Builder 是根据选项创建 Reader 实例的函数。
type Builder func(opts ...Option) Reader

// Registry manages registration of document readers.
// Registry 管理文档读取器的注册。
type Registry struct {
	mu sync.RWMutex `desc:"保护注册表的读写锁"`
	// extension -> builder
	// 将扩展名映射到读取器构造函数。
	readers map[string]Builder `desc:"已配置的读取器"`
}

// globalRegistry is the singleton registry instance.
// globalRegistry 是全局唯一的注册表实例。
var globalRegistry = &Registry{
	readers: make(map[string]Builder),
}

// RegisterReader registers a reader builder for specific file extensions.
// Extensions should include the dot prefix (e.g., ".pdf", ".txt").
// RegisterReader 为指定文件扩展名注册读取器构造函数。扩展名应带前导点，例如 .pdf 或 .txt。
func RegisterReader(extensions []string, builder Builder) {
	globalRegistry.mu.Lock()
	defer globalRegistry.mu.Unlock()

	for _, ext := range extensions {
		// Normalize extension to lowercase.
		// 将扩展名统一为小写。
		normalizedExt := strings.ToLower(ext)
		globalRegistry.readers[normalizedExt] = builder
	}
}

// GetReader returns a new reader instance for the given file extension with options.
// The extension should include the dot prefix (e.g., ".pdf").
// Returns nil and false if no reader is registered for the extension.
// GetReader 根据扩展名和选项创建读取器实例。扩展名应带前导点；未注册时返回 nil 和 false。
func GetReader(extension string, opts ...Option) (Reader, bool) {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()

	normalizedExt := strings.ToLower(extension)
	builder, exists := globalRegistry.readers[normalizedExt]
	if !exists {
		return nil, false
	}

	// Create a new instance with options
	// 按给定选项创建实例。
	return builder(opts...), true
}

// GetAllReaders returns all registered readers as a map of file type to reader.
// The returned map uses simplified type names (e.g., "text", "pdf") as keys.
// Each call creates new reader instances with the provided options.
// GetAllReaders 返回全部已注册的读取器，以简化的类型名（如 text 或 pdf）为键。每次调用都会按给定选项创建新实例。
func GetAllReaders(opts ...Option) map[string]Reader {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()

	result := make(map[string]Reader)
	processedTypes := make(map[string]bool)

	for ext, builder := range globalRegistry.readers {
		typeName := extensionToType(ext)

		// Skip if we've already processed this type.
		// 如果此类型已经处理过，则跳过。
		if processedTypes[typeName] {
			continue
		}
		processedTypes[typeName] = true

		// Create a new instance with options
		// 按给定选项创建实例。
		result[typeName] = builder(opts...)
	}
	return result
}

// extensionToType converts a file extension to a simplified type name.
// extensionToType 将文件扩展名转换为简化的类型名。
func extensionToType(ext string) string {
	// Remove the dot prefix if present.
	// 存在前导点时将其去除。
	ext = strings.TrimPrefix(ext, ".")

	// Map common extensions to type names.
	// 将常见扩展名映射为对应的类型名。
	switch ext {
	case "txt", "text":
		return "text"
	case "md", "markdown":
		return "markdown"
	case "json":
		return "json"
	case "csv":
		return "csv"
	case "pdf":
		return "pdf"
	case "docx", "doc":
		return "docx"
	case "py":
		return "python"
	default:
		return ext
	}
}

// GetRegisteredExtensions returns all registered file extensions.
// GetRegisteredExtensions 返回所有已注册的文件扩展名。
func GetRegisteredExtensions() []string {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()

	extensions := make([]string, 0, len(globalRegistry.readers))
	for ext := range globalRegistry.readers {
		extensions = append(extensions, ext)
	}
	return extensions
}

// ClearRegistry clears all registered readers (mainly for testing).
// ClearRegistry 清除全部读取器注册，主要供测试使用。
func ClearRegistry() {
	globalRegistry.mu.Lock()
	defer globalRegistry.mu.Unlock()

	globalRegistry.readers = make(map[string]Builder)
}
