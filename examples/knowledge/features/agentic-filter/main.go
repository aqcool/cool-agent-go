// Package main demonstrates agentic filter for intelligent metadata-based search.
//
// Required environment variables:
//   - OPENAI_API_KEY: Your OpenAI API key for LLM and embeddings
//   - OPENAI_BASE_URL: (Optional) Custom OpenAI API endpoint, defaults to https://api.openai.com/v1
//   - MODEL_NAME: (Optional) Model name to use, defaults to deepseek-v4-flash
//
// Example usage:
//
//	export OPENAI_API_KEY=sk-xxxx
//	export OPENAI_BASE_URL=https://api.openai.com/v1
//	export MODEL_NAME=deepseek-v4-flash
//	go run main.go
package main

import (
	"context"
	"flag"
	"fmt"
	"log"

	"github.com/aqcool/cool-agent-go/agent/llmagent"
	util "github.com/aqcool/cool-agent-go/examples/knowledge"
	"github.com/aqcool/cool-agent-go/examples/knowledge/ingest"
	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/embedder/openai"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	knowledgetool "github.com/aqcool/cool-agent-go/knowledge/tool"
	"github.com/aqcool/cool-agent-go/model"
	openaimodel "github.com/aqcool/cool-agent-go/model/openai"
	"github.com/aqcool/cool-agent-go/runner"
	sessioninmemory "github.com/aqcool/cool-agent-go/session/inmemory"
	"github.com/aqcool/cool-agent-go/tool"
)

var (
	defaultModelName = "deepseek-v4-flash"
	vectorStore      = flag.String("vectorstore", "inmemory", "Vector store type: inmemory|sqlitevec|pgvector|tcvector|elasticsearch")
)

func main() {
	flag.Parse()
	ctx := context.Background()
	modelName := util.GetEnvOrDefault("MODEL_NAME", defaultModelName)

	fmt.Println("🎯 Agentic Filter Demo")
	fmt.Println("======================")
	fmt.Printf("Model: %s\n", modelName)

	storeType := util.VectorStoreType(*vectorStore)
	vs, err := util.NewVectorStoreByType(storeType)
	if err != nil {
		log.Fatalf("Failed to create vector store: %v", err)
	}
	fmt.Printf("Vector Store: %s\n", storeType)

	kb, err := ingest.Run(ctx, ingest.Config{
		Inputs: []ingest.Input{
			{Key: "file", Value: file.Input{
				URI: util.ExampleDataPath("file/llm.md"), Title: "LLM Docs",
				Metadata: store.Metadata{"category": "documentation", "topic": "machine_learning", "content_type": "llm"},
			}},
			{Key: "file", Value: file.Input{
				URI: util.ExampleDataPath("file/golang.md"), Title: "Golang Docs",
				Metadata: store.Metadata{"category": "documentation", "topic": "programming", "content_type": "golang"},
			}},
		},
	},
		knowledge.WithVectorStore(vs),
		knowledge.WithEmbedder(openai.New()),
	)
	if err != nil {
		log.Fatalf("Failed to load: %v", err)
	}

	// Wait for data index refresh if needed
	util.WaitForIndexRefresh(storeType)

	knowledgeSearchTool := knowledgetool.NewAgenticFilterSearchTool(
		kb, map[string][]any{"metadata.category": {"documentation"}, "metadata.topic": {"machine_learning", "programming"}, "metadata.content_type": {"llm", "golang"}},
		knowledgetool.WithMaxResults(3),
	)

	// Create agent with tool configured explicitly
	agent := llmagent.New(
		"filter-assistant",
		llmagent.WithModel(openaimodel.New(modelName)),
		llmagent.WithTools([]tool.Tool{knowledgeSearchTool}),
	)

	// Create runner
	r := runner.NewRunner(
		"filter-chat",
		agent,
		runner.WithSessionService(sessioninmemory.NewSessionService()),
	)
	defer r.Close()

	// Test queries with different metadata filters
	queries := []string{
		"Find programming-related content",
		"Show me machine learning documentation",
		"What's in the golang content?",
	}

	for i, q := range queries {
		fmt.Printf("\n%d. 🔍 Query: %s\n", i+1, q)
		eventChan, err := r.Run(ctx, "user", fmt.Sprintf("session-%d", i),
			model.NewUserMessage(q))
		if err != nil {
			log.Printf("Query failed: %v", err)
			continue
		}

		fmt.Print("   🤖 Response: ")
		for evt := range eventChan {
			util.PrintEventWithToolCalls(evt)
			if evt.IsFinalResponse() && len(evt.Response.Choices) > 0 {
				fmt.Println(evt.Response.Choices[0].Message.Content)
			}
		}
	}
}
