package codeast

import (
	"errors"
	"path/filepath"
	"sync"
)

// ErrParserUnavailable indicates a directory parser is registered but its
// runtime dependency is missing or incompatible (e.g. the external interpreter
// it shells out to is not installed or too old). Callers that aggregate
// multiple languages may treat it as "skip this language" rather than failing
// the whole operation.
// 表示目录解析器已注册，但运行时依赖缺失或不兼容，例如解释器未安装或版本过低。多语言调用方可跳过该语言而不终止整个操作。
var ErrParserUnavailable = errors.New("codeast: directory parser runtime unavailable")

// FileType constants for directory parser registration.
// These mirror source.FileReaderType values and live here to avoid import cycles
// between codeast and source packages.
// 用于注册目录解析器的文件类型常量，取值与源包的读取器类型一致，单独定义以避免循环依赖。
const (
	FileTypeGo     = "go"
	FileTypeProto  = "proto"
	FileTypePython = "python"
)

// ParseOption configures a ParseDirectory call.
// 配置目录解析调用。
type ParseOption func(*parseOptions)

type parseOptions struct {
	concurrency  int      `desc:"并发数"`
	includeFiles []string `desc:"要包含的文件"`
}

// WithParseConcurrency sets the parser concurrency.
// Zero or negative values mean use the parser's default.
// 设置解析并发数，非正值表示使用解析器默认值。
func WithParseConcurrency(n int) ParseOption {
	return func(o *parseOptions) {
		o.concurrency = n
	}
}

// WithParseIncludeFiles limits directory parsing to the given absolute or
// directory-relative files when the parser supports scoped loading.
// 解析器支持范围限制时，仅处理指定文件，可使用绝对路径或目录相对路径。
func WithParseIncludeFiles(files []string) ParseOption {
	return func(o *parseOptions) {
		o.includeFiles = append([]string(nil), files...)
	}
}

// ParseConcurrency resolves the concurrency value from the given options.
// 从选项中读取并发数。
func ParseConcurrency(opts []ParseOption) int {
	o := &parseOptions{}
	for _, opt := range opts {
		opt(o)
	}
	return o.concurrency
}

// ParseIncludeFiles resolves the include-file list from the given options.
// 从选项中读取要包含的文件列表。
func ParseIncludeFiles(opts []ParseOption) []string {
	o := &parseOptions{}
	for _, opt := range opts {
		opt(o)
	}
	if len(o.includeFiles) == 0 {
		return nil
	}
	files := make([]string, 0, len(o.includeFiles))
	for _, file := range o.includeFiles {
		if file == "" {
			continue
		}
		if abs, err := filepath.Abs(file); err == nil {
			file = abs
		}
		files = append(files, filepath.Clean(file))
	}
	return files
}

// DirectoryParser parses code under a directory into a code AST result.
// 将目录内的代码解析为代码语法树结果。
type DirectoryParser interface {
	ParseDirectory(dirPath string, opts ...ParseOption) (*Result, error)
}

var (
	directoryParsersMu sync.RWMutex
	directoryParsers   = map[string]DirectoryParser{}
)

// RegisterDirectoryParser registers a directory parser for the given file type.
// Last registration wins.
// 为文件类型注册目录解析器，重复注册时以最后一次为准。
func RegisterDirectoryParser(fileType string, parser DirectoryParser) {
	directoryParsersMu.Lock()
	defer directoryParsersMu.Unlock()
	directoryParsers[fileType] = parser
}

// GetDirectoryParser returns the registered directory parser for the given file type.
// 获取指定文件类型已注册的目录解析器。
func GetDirectoryParser(fileType string) (DirectoryParser, bool) {
	directoryParsersMu.RLock()
	defer directoryParsersMu.RUnlock()
	p, ok := directoryParsers[fileType]
	return p, ok
}
