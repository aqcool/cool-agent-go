package openai_test

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/aqcool/cool-agent-go/knowledge/embedder/openai"
)

// ExampleNew demonstrates how to create a new OpenAI embedder with default settings.
// 演示按默认配置创建 OpenAI 嵌入器。
func ExampleNew() {
	embedder := openai.New()
	fmt.Printf("Created embedder with model: %d dimensions", embedder.GetDimensions())
	// Output: Created embedder with model: 1536 dimensions
}

// ExampleNew_customOptions demonstrates how to create an OpenAI embedder with custom options.
// 演示按自定义配置创建 OpenAI 嵌入器。
func ExampleNew_customOptions() {
	embedder := openai.New(
		openai.WithModel(openai.ModelTextEmbedding3Large),
		openai.WithDimensions(3072),
		openai.WithEncodingFormat(openai.EncodingFormatFloat),
		openai.WithUser("my-app-user-123"),
		openai.WithAPIKey("your-api-key-here"),
	)

	fmt.Printf("Model dimensions: %d", embedder.GetDimensions())
	// Output: Model dimensions: 3072
}

// ExampleEmbedder_GetEmbedding demonstrates basic embedding generation.
// 演示生成嵌入向量的基本步骤。
func ExampleEmbedder_GetEmbedding() {
	// Skip this example if no API key is available.
	// 没有 API 密钥时跳过此示例。
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		fmt.Println("Skipping example: OPENAI_API_KEY not set")
		return
	}

	// Create embedder with API key.
	// 使用 API 密钥创建嵌入器。
	embedder := openai.New(
		openai.WithAPIKey(apiKey),
		openai.WithModel(openai.ModelTextEmbedding3Small),
	)

	// Generate embedding for some text.
	// 为示例文本生成向量。
	ctx := context.Background()
	text := "The quick brown fox jumps over the lazy dog."

	embedding, err := embedder.GetEmbedding(ctx, text)
	if err != nil {
		log.Fatalf("Failed to get embedding: %v", err)
	}

	fmt.Printf("Generated embedding with %d dimensions", len(embedding))
	fmt.Printf("First few values: [%.4f, %.4f, %.4f, ...]",
		embedding[0], embedding[1], embedding[2])
}

func ExampleEmbedder_getEmbedding() {
	// Skip this example if no API key is available.
	// 没有 API 密钥时跳过此示例。
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		fmt.Println("Skipping example: OPENAI_API_KEY not set")
		return
	}

	// Create embedder.
	// 创建嵌入器。
	embedder := openai.New(
		openai.WithAPIKey(apiKey),
		openai.WithUser("example-user"),
	)

	// Generate embedding with usage information.
	// 生成嵌入向量并取得用量信息。
	ctx := context.Background()
	text := "This is a sample text for embedding generation."

	embedding, usage, err := embedder.GetEmbeddingWithUsage(ctx, text)
	if err != nil {
		log.Fatalf("Failed to get embedding with usage: %v", err)
	}

	fmt.Printf("Embedding dimensions: %d", len(embedding))
	if usage != nil {
		fmt.Printf("Tokens used: %v", usage["prompt_tokens"])
		fmt.Printf("Total tokens: %v", usage["total_tokens"])
	}
}

// ExampleEmbedder_batchProcessing demonstrates processing multiple texts.
// 演示处理多条文本。
func ExampleEmbedder_batchProcessing() {
	// Skip this example if no API key is available.
	// 没有 API 密钥时跳过此示例。
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		fmt.Println("Skipping example: OPENAI_API_KEY not set")
		return
	}

	// Create embedder.
	// 创建嵌入器。
	embedder := openai.New(
		openai.WithAPIKey(apiKey),
	)

	// Process multiple texts.
	// 处理多条文本。
	texts := []string{
		"Machine learning is a subset of artificial intelligence.",
		"Deep learning uses neural networks with multiple layers.",
		"Natural language processing helps computers understand text.",
	}

	ctx := context.Background()
	embeddings := make([][]float64, len(texts))

	for i, text := range texts {
		var err error
		embeddings[i], err = embedder.GetEmbedding(ctx, text)
		if err != nil {
			log.Fatalf("Failed to get embedding for text %d: %v", i, err)
		}
	}

	fmt.Printf("Generated %d embeddings", len(embeddings))
	fmt.Printf("Each embedding has %d dimensions", len(embeddings[0]))
}

// ExampleEmbedder_differentModels demonstrates using different embedding models.
// 演示使用不同的嵌入模型。
func ExampleEmbedder_differentModels() {
	models := []struct {
		name       string `desc:"测试用例名称"`
		model      string `desc:"模型"`
		dimensions int    `desc:"向量维数"`
	}{
		{"Small model", openai.ModelTextEmbedding3Small, 1536},
		{"Large model", openai.ModelTextEmbedding3Large, 3072},
		// Reduced dimensions
		// 降低向量维数。
		{"Custom dimensions", openai.ModelTextEmbedding3Small, 512},
	}

	for _, m := range models {
		embedder := openai.New(
			openai.WithModel(m.model),
			openai.WithDimensions(m.dimensions),
		)

		fmt.Printf("%s: %d dimensions\n", m.name, embedder.GetDimensions())
	}

	// Output:
	// Small model: 1536 dimensions
	// Large model: 3072 dimensions
	// Custom dimensions: 512 dimensions
}
