// Package main demonstrates how to preview chunking with document readers.
package main

import (
	"flag"
	"fmt"
	"log"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader"
	"github.com/aqcool/cool-agent-go/knowledge/document/reader/markdown"
	"github.com/aqcool/cool-agent-go/knowledge/source"
)

const (
	chunkSize       = 240
	chunkOverlap    = 24
	displayedChunks = 3
)

func main() {
	inputPath := flag.String(
		"input",
		"./chunking/samples/sample.md",
		"path to the document to chunk",
	)
	flag.Parse()
	r := markdown.New(reader.WithChunkSize(chunkSize), reader.WithChunkOverlap(chunkOverlap))
	chunks, err := r.ReadFromFile(*inputPath)
	if err != nil {
		log.Fatal(err)
	}
	printChunks("Markdown", "Format-aware reader", chunks)
	strategy := chunking.NewRecursiveChunking(chunking.WithRecursiveChunkSize(chunkSize), chunking.WithRecursiveOverlap(chunkOverlap))
	r = markdown.New(reader.WithCustomChunkingStrategy(strategy))
	chunks, err = r.ReadFromFile(*inputPath)
	if err != nil {
		log.Fatal(err)
	}
	printChunks("Custom strategy", "Recursive chunking", chunks)
}

func printChunks(title string, selection string, chunks []*document.Document) {
	fmt.Printf("\n%s\n", title)
	fmt.Printf(
		"  %s | chunk size: %d runes | overlap: %d runes | chunks: %d\n",
		selection,
		chunkSize,
		chunkOverlap,
		len(chunks),
	)

	limit := min(len(chunks), displayedChunks)
	for i := 0; i < limit; i++ {
		chunk := chunks[i]
		fmt.Printf(
			"\n  Chunk %d/%d | %d runes | %s\n",
			i+1,
			len(chunks),
			utf8.RuneCountInString(chunk.Content),
			chunkMetadata(chunk),
		)
		fmt.Printf("  %s\n", contentPreview(chunk.Content))
	}
	if len(chunks) > limit {
		fmt.Printf("\n  ... %d more chunks\n", len(chunks)-limit)
	}
}

func chunkMetadata(chunk *document.Document) string {
	values := []string{
		fmt.Sprintf("index=%v", chunk.Metadata[source.MetaChunkIndex]),
		fmt.Sprintf("chunk_size=%v", chunk.Metadata[source.MetaChunkSize]),
	}
	if overlap, ok := chunk.Metadata[source.MetaOverlappedContentSize]; ok {
		values = append(values, fmt.Sprintf("overlapped_content_size=%v", overlap))
	}
	if headerPath, ok := chunk.Metadata[source.MetaMarkdownHeaderPath]; ok {
		values = append(values, fmt.Sprintf("markdown_header_path=%v", headerPath))
	}
	return "metadata{" + strings.Join(values, ", ") + "}"
}

func contentPreview(content string) string {
	const maxRunes = 180

	normalized := strings.Join(strings.Fields(content), " ")
	runes := []rune(normalized)
	if len(runes) <= maxRunes {
		return normalized
	}
	return string(runes[:maxRunes]) + "..."
}
