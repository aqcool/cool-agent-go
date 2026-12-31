// Package main demonstrates using file sources with different formats.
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
	_ "github.com/aqcool/cool-agent-go/knowledge/document/reader/pdf"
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
	fmt.Println("📄 File Source Demo")
	fmt.Println("===================")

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
				Metadata: store.Metadata{"category": "machine_learning", "format": "markdown"},
			}},
			{Key: "file", Value: file.Input{
				URI: util.ExampleDataPath("file/golang.md"), Title: "Golang Docs",
				Metadata: store.Metadata{"category": "programming", "format": "markdown"},
			}},
		},
	},
		knowledge.WithVectorStore(vs),
		knowledge.WithEmbedder(openai.New()),
	)
	if err != nil {
		log.Fatalf("Failed to load: %v", err)
	}

	// Create knowledge search tool
	searchTool := knowledgetool.NewKnowledgeSearchTool(kb)

	// Create agent
	agent := llmagent.New(
		"file-assistant",
		llmagent.WithModel(openaimodel.New(modelName)),
		llmagent.WithTools([]tool.Tool{searchTool}),
	)

	// Create runner
	r := runner.NewRunner(
		"file-chat",
		agent,
		runner.WithSessionService(sessioninmemory.NewSessionService()),
	)
	defer r.Close()

	// Test query
	fmt.Println("\n🔍 Testing knowledge search...")
	eventChan, err := r.Run(ctx, "user", "session-1",
		model.NewUserMessage("What is the difference between LLMs and traditional programming?"))
	if err != nil {
		log.Fatalf("Run failed: %v", err)
	}

	fmt.Print("🤖 Response: ")
	for evt := range eventChan {
		util.PrintEventWithToolCalls(evt)
		if evt.IsFinalResponse() && len(evt.Response.Choices) > 0 {
			fmt.Println(evt.Response.Choices[0].Message.Content)
		}
	}
}
