// Package main demonstrates document transformation capabilities using transformers.
//
// Required environment variables:
//   - OPENAI_API_KEY: Your OpenAI API key for embeddings
//   - OPENAI_BASE_URL: (Optional) Custom OpenAI API endpoint
//
// Example usage:
//
//	export OPENAI_API_KEY=sk-xxxx
//	export OPENAI_BASE_URL=https://api.openai.com/v1
//	go run main.go
package main

import (
	"context"
	"fmt"
	"github.com/aqcool/cool-agent-go/knowledge/document"
	"log"
	"os"

	util "github.com/aqcool/cool-agent-go/examples/knowledge"
	"github.com/aqcool/cool-agent-go/examples/knowledge/ingest"
	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/embedder/openai"
	"github.com/aqcool/cool-agent-go/knowledge/source/text"
	"github.com/aqcool/cool-agent-go/knowledge/transform"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore"
	"github.com/aqcool/cool-agent-go/knowledge/vectorstore/inmemory"
)

func main() {
	ctx := context.Background()

	fmt.Println("Transform Demo")
	fmt.Println("==============")

	// Example 1: No transformer (baseline)
	// Shows original content with tabs, multiple spaces, and "xxxxx" patterns
	fmt.Println("\n1. No Transformer (baseline)")
	runDemo(ctx, "No Transform")

	// Example 2: CharFilter - Remove tab characters
	// Removes all \t characters from the content
	fmt.Println("\n2. CharFilter: Remove tabs")
	charFilter := transform.NewCharFilter("\t")
	runDemo(ctx, "CharFilter", charFilter)

	// Example 3: CharDedup - Collapse consecutive spaces and 'x' characters
	// "     " -> " " and "xxxxx" -> "x"
	fmt.Println("\n3. CharDedup: Collapse consecutive spaces and 'x' characters")
	charDedup := transform.NewCharDedup(" ", "x")
	runDemo(ctx, "CharDedup", charDedup)

	// Example 4: Combined transformers
	// First remove tabs, then collapse spaces and 'x' characters
	fmt.Println("\n4. Combined: CharFilter(tabs) + CharDedup(spaces, x)")
	filter := transform.NewCharFilter("\t")
	dedup := transform.NewCharDedup(" ", "x")
	runDemo(ctx, "Combined", filter, dedup)
}

func runDemo(ctx context.Context, demoName string, transformers ...transform.Transformer) {
	raw, err := os.ReadFile(util.ExampleDataPath("file/content_transform.md"))
	if err != nil {
		log.Print(err)
		return
	}
	docs := []*document.Document{{Content: string(raw)}}
	for _, tr := range transformers {
		docs, err = tr.Preprocess(docs)
		if err != nil {
			log.Print(err)
			return
		}
	}
	vs := inmemory.New()
	kb, err := ingest.Run(ctx, ingest.Config{
		Inputs: []ingest.Input{
			{Key: "text", Value: text.Input{Title: demoName, ContentType: "text/markdown", Content: docs[0].Content}},
		},
	},
		knowledge.WithVectorStore(vs),
		knowledge.WithEmbedder(openai.New()),
	)
	if err != nil {
		log.Printf("Failed to load %s: %v", demoName, err)
		return
	}

	// Show document info
	count, err := vs.Count(ctx)
	if err != nil {
		log.Printf("Failed to get document info: %v", err)
		return
	}

	fmt.Printf("   Source: %s\n", demoName)
	fmt.Printf("   Total chunks: %d\n", int(count))

	// Search to get all chunks content
	result, err := kb.Search(ctx, &knowledge.SearchRequest{
		Query:      "",
		MaxResults: int(count),
		SearchMode: vectorstore.SearchModeFilter,
	})
	if err != nil {
		log.Printf("Failed to search %s: %v", demoName, err)
		return
	}

	// Show all chunks
	for i, res := range result.Documents {
		content := res.Document.Content
		fmt.Printf("   Chunk %d: %q\n", i+1, content)
	}
}
