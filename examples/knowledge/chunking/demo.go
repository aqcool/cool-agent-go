// Package chunkingdemo shares the sample and strategy execution used by the
// command-line and web chunking examples.
package chunkingdemo

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	frameworkchunking "github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/cooldoc"
)

const (
	defaultChunkSize     = 1024
	defaultJSONChunkSize = 2000
)

//go:embed samples/sample.md
var sampleMarkdown string

//go:embed samples/sample-edge.md
var sampleEdgeMarkdown string

//go:embed samples/sample-boundaries.md
var sampleBoundariesMarkdown string

//go:embed samples/sample-catalog.md
var sampleCatalogMarkdown string

//go:embed samples/sample.txt
var sampleText string

//go:embed samples/sample.csv
var sampleCSV string

//go:embed samples/sample.json
var sampleJSON string

// SampleDocument describes one document bundled with the example.
type SampleDocument struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

var sampleDocuments = []SampleDocument{
	{
		ID:          "markdown-overview",
		Name:        "sample.md",
		Label:       "Markdown overview",
		Description: "Headings, a table, mixed Chinese and English, a fenced code block, emoji, and a long token.",
		Content:     sampleMarkdown,
	},
	{
		ID:          "markdown-edge-cases",
		Name:        "sample-edge.md",
		Label:       "Markdown edge cases",
		Description: "Sparse headings, nested blocks, a wide table, a code block larger than a small chunk budget, and Unicode edge cases.",
		Content:     sampleEdgeMarkdown,
	},
	{
		ID:          "markdown-boundaries",
		Name:        "sample-boundaries.md",
		Label:       "Text boundary cases",
		Description: "Strict overlap budgets, Markdown section packing, English and CJK boundaries, numeric dots, version labels, punctuation clusters, and rune fallback.",
		Content:     sampleBoundariesMarkdown,
	},
	{
		ID:          "markdown-value-catalog",
		Name:        "sample-catalog.md",
		Label:       "Markdown value catalog",
		Description: "A realistic reference-document shape with grouped rows, several tables, short sections, and one long table cell.",
		Content:     sampleCatalogMarkdown,
	},
	{
		ID:          "plain-text",
		Name:        "sample.txt",
		Label:       "Plain text",
		Description: "Paragraph, sentence, whitespace, CJK punctuation, emoji, and unbroken-token boundaries for plain text.",
		Content:     sampleText,
	},
	{
		ID:          "csv-records",
		Name:        "sample.csv",
		Label:       "CSV records",
		Description: "Multilingual rows, empty fields, emoji, URLs, and long values parsed by CoolDoc before chunking.",
		Content:     sampleCSV,
	},
	{
		ID:          "nested-json",
		Name:        "sample.json",
		Label:       "Nested JSON",
		Description: "Nested objects, arrays, multilingual strings, empty values, and large properties for JSONChunking.",
		Content:     sampleJSON,
	},
}

// Result contains the chunks produced by one strategy.
type Result struct {
	Name      string
	Format    string
	Automatic bool
	ChunkSize int
	Overlap   int
	SizeUnit  string
	Chunks    []*document.Document
}

// Sample returns the bundled Markdown document.
func Sample() string {
	return sampleMarkdown
}

// Samples returns the documents bundled with the interactive example.
func Samples() []SampleDocument {
	result := make([]SampleDocument, len(sampleDocuments))
	copy(result, sampleDocuments)
	return result
}

// Run applies the selected chunking strategies to a document.
func Run(
	strategyName string,
	documentName string,
	content string,
	chunkSize int,
	overlap int,
) ([]Result, error) {
	if strategyName == "" {
		strategyName = "auto"
	}
	if chunkSize < 0 {
		return nil, fmt.Errorf("chunk size must not be negative")
	}
	if documentName == "" {
		documentName = "document.txt"
	}
	automatic := strategyName == "auto"
	ext := strings.ToLower(filepath.Ext(documentName))
	format := ""
	if automatic {
		switch ext {
		case ".md", ".markdown":
			format, strategyName = "Markdown", "markdown"
		case ".json":
			format, strategyName = "JSON", "json"
		case ".csv":
			format, strategyName = "CSV", "fixed"
			layout, err := cooldoc.New().Parse(context.Background(), extractor.Input{Filename: documentName, Reader: strings.NewReader(content)})
			if err != nil {
				return nil, err
			}
			var lines []string
			for _, b := range layout.Blocks {
				if b.Table == nil {
					continue
				}
				for _, row := range b.Table.Rows {
					for i, v := range row {
						row[i] = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\n", " "))
					}
					lines = append(lines, strings.Join(row, " | "))
				}
			}
			content = strings.Join(lines, "\n")
		default:
			format, strategyName = "Text", "fixed"
		}
	}
	effectiveChunkSize := resolveChunkSize(strategyName, chunkSize)
	if overlap < 0 || overlap >= effectiveChunkSize {
		return nil, fmt.Errorf("overlap must be between 0 and chunk size - 1")
	}
	if strategyName == "json" && overlap != 0 {
		return nil, fmt.Errorf("json chunking does not support overlap")
	}

	fixedOptions := []frameworkchunking.Option{
		frameworkchunking.WithChunkSize(effectiveChunkSize),
		frameworkchunking.WithOverlap(overlap),
	}
	if ext == ".csv" {
		fixedOptions = append(
			fixedOptions,
			frameworkchunking.WithPreserveLines(),
		)
	}
	strategies := []struct {
		name     string
		strategy frameworkchunking.Splitter
	}{
		{
			name:     "fixed",
			strategy: frameworkchunking.NewFixedSizeChunking(fixedOptions...),
		},
		{
			name: "recursive",
			strategy: frameworkchunking.NewRecursiveChunking(
				frameworkchunking.WithRecursiveChunkSize(effectiveChunkSize),
				frameworkchunking.WithRecursiveOverlap(overlap),
			),
		},
		{
			name: "markdown",
			strategy: frameworkchunking.NewMarkdownChunking(
				frameworkchunking.WithMarkdownChunkSize(effectiveChunkSize),
				frameworkchunking.WithMarkdownOverlap(overlap),
			),
		},
		{
			name: "json",
			strategy: frameworkchunking.NewJSONChunking(
				frameworkchunking.WithJSONChunkSize(effectiveChunkSize),
			),
		},
	}

	if strategyName == "all" {
		// JSONChunking requires JSON input. Include it when the selected input
		// is valid JSON; otherwise compare only the text strategies.
		if !json.Valid([]byte(content)) {
			strategies = strategies[:3]
		}
	} else {
		selected := strategies[:0]
		for _, candidate := range strategies {
			if candidate.name == strategyName {
				selected = append(selected, candidate)
			}
		}
		if len(selected) == 0 {
			return nil, fmt.Errorf(
				"unknown strategy %q; use auto, all, fixed, recursive, markdown, or json",
				strategyName,
			)
		}
		strategies = selected
	}

	doc := &document.Document{
		ID:      "chunking-demo",
		Name:    documentName,
		Content: content,
	}
	results := make([]Result, 0, len(strategies))
	for _, candidate := range strategies {
		chunks, err := candidate.strategy.Split(doc)
		if err != nil {
			return nil, fmt.Errorf("%s chunking: %w", candidate.name, err)
		}
		resultOverlap := overlap
		if candidate.name == "json" {
			resultOverlap = 0
		}
		results = append(results, Result{
			Name: candidate.name, Format: format, Automatic: automatic,
			ChunkSize: effectiveChunkSize,
			Overlap:   resultOverlap,
			SizeUnit:  sizeUnit(candidate.name),
			Chunks:    chunks,
		})
	}
	return results, nil
}

func resolveChunkSize(strategyName string, configuredSize int) int {
	if configuredSize > 0 {
		return configuredSize
	}
	if strategyName == "json" {
		return defaultJSONChunkSize
	}
	return defaultChunkSize
}

func sizeUnit(strategyName string) string {
	if strategyName == "json" {
		return "bytes"
	}
	return "runes"
}

// BoundaryOverlap returns the rune length shared by the end of previous and
// the beginning of current, up to limit.
func BoundaryOverlap(previous string, current string, limit int) int {
	previousRunes := []rune(previous)
	currentRunes := []rune(current)
	maxSize := min(limit, len(previousRunes), len(currentRunes))
	for size := maxSize; size > 0; size-- {
		if string(previousRunes[len(previousRunes)-size:]) == string(currentRunes[:size]) {
			return size
		}
	}
	return 0
}
