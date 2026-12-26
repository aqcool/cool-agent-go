// Package dir provides directory-based knowledge source implementation.
// dir 包提供读取本地目录的知识源。
package dir

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/ocr"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	isource "github.com/aqcool/cool-agent-go/knowledge/source/internal/source"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
)

const (
	defaultDirSourceName = "Directory Source"
)

// Source represents a knowledge source for directory-based content.
// Source 表示以本地目录为输入的知识源。
type Source struct {
	dirPaths []string                 `desc:"待扫描的目录路径"`
	name     string                   `desc:"知识源名称"`
	metadata map[string]any           `desc:"应用到文档的自定义元数据"`
	readers  map[string]reader.Reader `desc:"按文件类型索引的读取器"`
	// Optional: filter by file extensions
	// 可选：按扩展名筛选文件。
	fileExtensions []string `desc:"可选的文件扩展名筛选列表"`
	// Whether to process subdirectories
	// 是否处理子目录。
	recursive              bool                    `desc:"是否递归处理子目录"`
	chunkSize              int                     `desc:"默认分块策略的分块大小"`
	chunkOverlap           int                     `desc:"默认分块策略中相邻分块的重叠大小"`
	customChunkingStrategy chunking.Strategy       `desc:"用于替换读取器默认策略的自定义分块策略"`
	ocrExtractor           ocr.Extractor           `desc:"用于识别文档内图像文字的 OCR 提取器"`
	transformers           []transform.Transformer `desc:"在分块前后应用于文档的转换器"`
	fileReaderType         source.FileReaderType   `desc:"指定的读取器类型，为空时使用默认类型检测"`
	contentExtractor       extractor.Extractor     `desc:"用于提取受支持格式内容的提取器"`
}

// New creates a new directory knowledge source.
// New 创建目录知识源。
func New(dirPaths []string, opts ...Option) *Source {
	s := &Source{
		dirPaths: dirPaths,
		name:     defaultDirSourceName,
		metadata: make(map[string]any),
		// Default to non-recursive.
		// 默认不递归。
		recursive:    false,
		chunkSize:    0,
		chunkOverlap: 0,
	}

	// Apply options first so chunk configuration is set.
	// 先应用选项，确保分块配置就绪。
	for _, opt := range opts {
		opt(s)
	}

	// Initialize readers with potential custom chunk configuration.
	// 初始化读取器，并应用已配置的自定义分块设置。
	s.initializeReaders()

	return s
}

// initializeReaders sets up readers for different file types.
// initializeReaders 为不同文件类型配置读取器。
func (s *Source) initializeReaders() {
	// Build reader options - pass all configurations to internal source layer
	// 构造读取器选项，将配置传给内部知识源工具。
	var readerOpts []isource.ReaderOption
	if s.chunkSize != 0 {
		readerOpts = append(readerOpts, isource.WithChunkSize(s.chunkSize))
	}
	if s.chunkOverlap != 0 {
		readerOpts = append(readerOpts, isource.WithChunkOverlap(s.chunkOverlap))
	}
	if s.customChunkingStrategy != nil {
		readerOpts = append(readerOpts, isource.WithCustomChunkingStrategy(s.customChunkingStrategy))
	}
	if s.ocrExtractor != nil {
		readerOpts = append(readerOpts, isource.WithOCRExtractor(s.ocrExtractor))
	}
	if len(s.transformers) > 0 {
		readerOpts = append(readerOpts, isource.WithTransformers(s.transformers...))
	}

	// Initialize readers with configuration
	// 按配置初始化读取器。
	s.readers = isource.GetReaders(readerOpts...)
}

// getFileType determines the file type based on the file extension.
// getFileType 根据扩展名确定文件类型。
func (s *Source) getFileType(filePath string) string {
	return isource.ResolveFileType(string(s.fileReaderType), isource.GetFileType(filePath))
}

// ReadDocuments reads all files in the directories and returns documents using appropriate readers.
// ReadDocuments 使用相应的读取器处理目录中的文件并返回文档。
func (s *Source) ReadDocuments(ctx context.Context) ([]*document.Document, error) {
	if len(s.dirPaths) == 0 {
		// Skip if no directory paths provided.
		// 未提供目录路径时跳过。
		return nil, nil
	}

	var allDocuments []*document.Document
	var totalFiles int

	for _, dirPath := range s.dirPaths {
		if dirPath == "" {
			continue
		}

		// Get all file paths in the directory.
		// 获取目录中的文件路径。
		filePaths, err := s.getFilePaths(dirPath)
		if err != nil {
			// Log error but continue with other directories.
			// 记录错误并继续处理其他目录。
			fmt.Printf("Warning: failed to get file paths from directory %s: %v\n", dirPath, err)
			continue
		}

		if len(filePaths) == 0 {
			fmt.Printf("Warning: no files found in directory: %s\n", dirPath)
			continue
		}

		totalFiles += len(filePaths)

		for _, filePath := range filePaths {
			documents, err := s.processFile(ctx, filePath)
			if err != nil {
				// Log error but continue with other files.
				// 记录错误并继续处理其他文件。
				fmt.Printf("Warning: failed to process file %s: %v\n", filePath, err)
				continue
			}
			allDocuments = append(allDocuments, documents...)
		}
	}

	if totalFiles == 0 {
		return nil, fmt.Errorf("no files found in any of the provided directories")
	}

	return allDocuments, nil
}

// Name returns the name of this source.
// Name 返回此知识源的名称。
func (s *Source) Name() string {
	return s.name
}

// Type returns the type of this source.
// Type 返回此知识源的类型。
func (s *Source) Type() string {
	return source.TypeDir
}

// getFilePaths returns all file paths in the specified directory.
// getFilePaths 返回指定目录中的文件路径。
func (s *Source) getFilePaths(dirPath string) ([]string, error) {
	var filePaths []string

	err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip directories if not recursive.
		// 未开启递归时跳过子目录。
		if info.IsDir() {
			if path == dirPath {
				// Process the root directory.
				// 处理根目录。
				return nil
			}
			if !s.recursive {
				return filepath.SkipDir
			}
			return nil
		}

		// Skip if not a regular file.
		// 跳过非普通文件。
		if !info.Mode().IsRegular() {
			return nil
		}

		// Filter by file extension if specified.
		// 配置了扩展名时，按扩展名过滤文件。
		if len(s.fileExtensions) > 0 {
			ext := strings.ToLower(filepath.Ext(path))
			found := false
			for _, allowedExt := range s.fileExtensions {
				if ext == allowedExt {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
		}

		filePaths = append(filePaths, path)
		return nil
	})
	return filePaths, err
}

// processFile processes a single file and returns its documents.
// processFile 处理单个文件并返回生成的文档。
func (s *Source) processFile(ctx context.Context, filePath string) ([]*document.Document, error) {
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}
	if !fileInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", filePath)
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	fileName := filepath.Base(filePath)

	var documents []*document.Document

	// If a content extractor is configured and supports this extension, use it.
	// 如果已配置内容提取器且它支持此扩展名，则使用该提取器。
	if s.contentExtractor != nil && extractor.Supports(s.contentExtractor, ext) {
		documents, err = s.extractAndRead(ctx, filePath, fileName)
	} else {
		documents, err = s.readWithReader(filePath)
	}
	if err != nil {
		return nil, err
	}

	// Create metadata for this file.
	// 为当前文件构造元数据。
	metadata := make(map[string]any)
	for k, v := range s.metadata {
		metadata[k] = v
	}
	metadata[source.MetaSource] = source.TypeDir
	metadata[source.MetaFilePath] = filePath
	metadata[source.MetaFileName] = filepath.Base(filePath)
	metadata[source.MetaFileExt] = filepath.Ext(filePath)
	metadata[source.MetaFileSize] = fileInfo.Size()
	metadata[source.MetaFileMode] = fileInfo.Mode().String()
	metadata[source.MetaModifiedAt] = fileInfo.ModTime().UTC()

	// Get absolute path for URI
	// Not include ip address and port
	// 使用绝对路径构造文件 URI，不包含 IP 地址和端口。

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}
	fileURL := (&url.URL{Scheme: "file", Path: absPath}).String()
	metadata[source.MetaURI] = fileURL
	metadata[source.MetaSourceName] = s.name

	// Add metadata to all documents.
	// 为所有生成的文档补充元数据。
	for _, doc := range documents {
		if doc.Metadata == nil {
			doc.Metadata = make(map[string]any)
		}
		for k, v := range metadata {
			doc.Metadata[k] = v
		}
	}

	return documents, nil
}

// extractAndRead uses the content extractor to convert the file, then pipes
// the result through the appropriate reader for chunking and processing.
// extractAndRead 先提取文件内容，再交由对应的读取器进行分块和后续处理。
func (s *Source) extractAndRead(ctx context.Context, filePath, fileName string) ([]*document.Document, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file for extraction: %w", err)
	}
	defer f.Close()

	result, err := s.contentExtractor.ExtractFromReader(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("content extraction failed: %w", err)
	}

	r, exists := s.readers[result.Format]
	if !exists {
		return nil, fmt.Errorf("no reader available for extracted format: %s", result.Format)
	}

	return r.ReadFromReader(fileName, result.Reader)
}

// readWithReader uses the registered reader to process the file directly.
// readWithReader 使用已注册的读取器直接处理文件。
func (s *Source) readWithReader(filePath string) ([]*document.Document, error) {
	fileType := s.getFileType(filePath)
	r, exists := s.readers[fileType]
	if !exists {
		return nil, fmt.Errorf("no reader available for file type: %s", fileType)
	}
	documents, err := r.ReadFromFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file with reader: %w", err)
	}
	return documents, nil
}

// SetMetadata sets a metadata value for the directory source.
// SetMetadata 设置目录知识源的一项元数据。
func (s *Source) SetMetadata(key string, value any) {
	s.metadata[key] = value
}

// GetMetadata returns the metadata associated with this source.
// GetMetadata 返回此知识源的元数据。
func (s *Source) GetMetadata() map[string]any {
	result := make(map[string]any)
	for k, v := range s.metadata {
		result[k] = v
	}
	return result
}
