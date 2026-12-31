// Package main demonstrates basic knowledge integration.
// This is the simplest example to get started with knowledge-enhanced chat.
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
	"os"
	"strings"

	"github.com/aqcool/cool-agent-go/agent/llmagent"
	util "github.com/aqcool/cool-agent-go/examples/knowledge"
	"github.com/aqcool/cool-agent-go/examples/knowledge/ingest"
	"github.com/aqcool/cool-agent-go/knowledge"
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/pdf"
	"github.com/aqcool/cool-agent-go/knowledge/embedder/openai"
	"github.com/aqcool/cool-agent-go/knowledge/source/dir"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	knowledgetool "github.com/aqcool/cool-agent-go/knowledge/tool"
	"github.com/aqcool/cool-agent-go/model"
	openaimodel "github.com/aqcool/cool-agent-go/model/openai"
	"github.com/aqcool/cool-agent-go/runner"
	sessioninmemory "github.com/aqcool/cool-agent-go/session/inmemory"
	"github.com/aqcool/cool-agent-go/tool"
)

var (
	defaultQuery = "What are Large Language Models and how do they work?"
	modelName    = getEnvOrDefault("MODEL_NAME", "deepseek-v4-flash")
	vectorStore  = flag.String("vectorstore", "inmemory", "Vector store type: inmemory|sqlitevec|pgvector|tcvector|elasticsearch")
	query        = flag.String("query", defaultQuery, "Query to ask the knowledge base")
)

func main() {
	flag.Parse()
	ctx := context.Background()

	fmt.Println("🧠 Basic Knowledge Chat Demo")
	fmt.Printf("Model: %s\n", modelName)
	fmt.Println(strings.Repeat("=", 50))

	storeType := util.VectorStoreType(*vectorStore)
	vs, err := util.NewVectorStoreByType(storeType)
	if err != nil {
		log.Fatalf("Failed to create vector store: %v", err)
	}
	fmt.Printf("Vector Store: %s\n", storeType)

	emb := openai.New()

	kb, err := ingest.Run(ctx, ingest.Config{
		Root: util.ExampleDataPath("dir"),
		Inputs: []ingest.Input{
			{Key: "file", Value: file.Input{URI: util.ExampleDataPath("file/llm.md")}},
			{Key: "dir", Value: dir.Input{Recursive: true}},
		},
	},
		knowledge.WithVectorStore(vs),
		knowledge.WithEmbedder(emb),
	)
	if err != nil {
		log.Fatalf("Failed to load knowledge: %v", err)
	}

	// Wait for data refresh if needed
	util.WaitForIndexRefresh(storeType)

	searchTool := knowledgetool.NewKnowledgeSearchTool(kb, knowledgetool.WithMaxResults(3))

	agent := llmagent.New(
		"basic-assistant",
		llmagent.WithModel(openaimodel.New(modelName)),
		llmagent.WithTools([]tool.Tool{searchTool}),
	)

	r := runner.NewRunner(
		"basic-chat",
		agent,
		runner.WithSessionService(sessioninmemory.NewSessionService()),
	)
	defer r.Close()

	// 9. Run query
	fmt.Printf("\n💬 Query: %s\n", *query)
	fmt.Println(strings.Repeat("=", 50))

	eventChan, err := r.Run(ctx, "user", "session-1", model.NewUserMessage(*query))
	if err != nil {
		log.Fatalf("❌ Error: %v", err)
	}

	// Process events and print tool calls/responses
	var fullResponse strings.Builder
	for evt := range eventChan {
		util.PrintEventWithToolCalls(evt)

		if len(evt.Response.Choices) == 0 {
			continue
		}

		choice := evt.Response.Choices[0]

		// Collect streaming content
		if choice.Delta.Content != "" {
			fullResponse.WriteString(choice.Delta.Content)
		}

		// Print final response
		if evt.IsFinalResponse() {
			if fullResponse.Len() > 0 {
				fmt.Printf("\n🤖 Final Answer:\n%s\n", fullResponse.String())
			} else if choice.Message.Content != "" {
				fmt.Printf("\n🤖 Final Answer:\n%s\n", choice.Message.Content)
			}
		}
	}

	fmt.Println("\n✅ Done!")
}

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
