package code_test

import (
	"context"
	"encoding/json"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code"
	"strings"
	"testing"
)

func TestASTExtraction_LineNumbers(t *testing.T) {
	protoContent := `syntax = "proto3";

package test;

// User message comment
message User {
  string id = 1;
  string name = 2;
}

// Status enum comment
enum Status {
  UNKNOWN = 0;
  ACTIVE = 1;
}

// UserService comment
service UserService {
  rpc GetUser(GetUserRequest) returns (User);
}

message GetUserRequest {
  string id = 1;
}
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	// Should have: User (msg), Status (enum), UserService (svc), GetUser (rpc), GetUserRequest (msg)
	// 应包含用户消息、状态枚举、用户服务、获取用户的 RPC 和请求消息。
	if len(layout.Blocks) < 5 {
		t.Fatalf("expected at least 5 documents, got %d", len(layout.Blocks))
	}

	// Find User message document
	// 查找 User 消息的文档。
	var userDoc *extractor.Block
	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		if doc.Metadata["trpc_ast_type"] == "message" &&
			doc.Metadata["trpc_ast_name"] == "User" {
			userDoc = doc
			break
		}
	}

	if userDoc == nil {
		t.Fatal("User message document not found")
	}

	// Check line numbers (User message starts at line 6)
	// 检查行号，User 消息应从第 6 行开始。
	if startLine, ok := userDoc.Metadata["trpc_ast_line_start"].(int); !ok || startLine != 6 {
		t.Errorf("expected line_start=6 for User message, got %v", userDoc.Metadata["trpc_ast_line_start"])
	}
}

func TestASTExtraction_Comments(t *testing.T) {
	protoContent := `syntax = "proto3";
package test;

// This is the User service
// It handles user operations
service UserService {
  // Get a user by ID
  rpc GetUser(GetUserRequest) returns (User);
}

message GetUserRequest {
  string id = 1;
}

message User {
  string id = 1;
}
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	// Find service document
	// 查找服务文档。
	var svcDoc *extractor.Block
	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		if doc.Metadata["trpc_ast_type"] == "service" {
			svcDoc = doc
			break
		}
	}

	if svcDoc == nil {
		t.Fatal("service document not found")
	}

	// Check that comment is included in embedding text
	// 检查嵌入文本是否包含注释。
	if !strings.Contains(svcDoc.EmbeddingText, "User service") {
		t.Error("expected embedding text to contain 'User service' comment")
	}
}

func TestASTExtraction_EnumValues(t *testing.T) {
	protoContent := `syntax = "proto3";
package test;

enum Status {
  UNKNOWN = 0;
  ACTIVE = 1;
  INACTIVE = 2;
}
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	// Find enum document
	// 查找枚举文档。
	var enumDoc *extractor.Block
	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		if doc.Metadata["trpc_ast_type"] == "enum" {
			enumDoc = doc
			break
		}
	}

	if enumDoc == nil {
		t.Fatal("enum document not found")
	}

	// Check enum values
	// 检查枚举值。
	values, ok := enumDoc.Metadata["trpc_ast_enum_values"].([]string)
	if !ok {
		t.Fatalf("expected enum values, got %T", enumDoc.Metadata["trpc_ast_enum_values"])
	}

	if len(values) != 3 {
		t.Errorf("expected 3 enum values, got %d", len(values))
	}
}

func TestASTExtraction_StreamingRPC(t *testing.T) {
	protoContent := `syntax = "proto3";
package test;

service ChatService {
  rpc Chat(stream ChatMessage) returns (stream ChatMessage);
  rpc SendMessage(ChatMessage) returns (Ack);
}

message ChatMessage {
  string text = 1;
}

message Ack {
  bool success = 1;
}
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	// Find streaming RPC
	// 查找流式 RPC。
	var streamingRPC *extractor.Block
	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		if doc.Metadata["trpc_ast_type"] == "rpc" &&
			doc.Metadata["trpc_ast_name"] == "Chat" {
			streamingRPC = doc
			break
		}
	}

	if streamingRPC == nil {
		t.Fatal("streaming RPC document not found")
	}

	// Check streaming flags
	// 检查流式调用标志。
	if clientStreaming, ok := streamingRPC.Metadata["trpc_ast_client_streaming"].(bool); !ok || !clientStreaming {
		t.Error("expected Chat RPC to have client_streaming=true")
	}

	if serverStreaming, ok := streamingRPC.Metadata["trpc_ast_server_streaming"].(bool); !ok || !serverStreaming {
		t.Error("expected Chat RPC to have server_streaming=true")
	}

	// Check signature
	// 检查签名。
	sig, ok := streamingRPC.Metadata["trpc_ast_signature"].(string)
	if !ok {
		t.Fatal("expected RPC signature in metadata")
	}

	if !strings.Contains(sig, "stream") {
		t.Errorf("expected signature to contain 'stream', got: %s", sig)
	}

	if _, ok := streamingRPC.Metadata["trpc_ast_services"]; ok {
		t.Errorf("expected rpc doc not to include trpc_ast_services, got %v", streamingRPC.Metadata["trpc_ast_services"])
	}
}

func TestASTExtraction_NestedMessages(t *testing.T) {
	protoContent := `syntax = "proto3";
package test;

message Outer {
  string name = 1;

  message Inner {
    int32 value = 1;
  }

  Inner inner = 2;
}
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	// Should have both Outer and Inner messages
	// 应同时存在内外两层消息。
	var outerFound, innerFound bool
	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		if doc.Metadata["trpc_ast_type"] == "message" {
			if doc.Metadata["trpc_ast_name"] == "Outer" {
				outerFound = true
			}
			if doc.Metadata["trpc_ast_name"] == "Inner" {
				innerFound = true
			}
		}
	}

	if !outerFound {
		t.Error("Outer message not found")
	}
	if !innerFound {
		t.Error("Inner message not found")
	}
}

func TestEntityCount(t *testing.T) {
	protoContent := `syntax = "proto3";
package example.v1;

import "google/protobuf/timestamp.proto";

option go_package = "github.com/example/api";

// User represents a user
message User {
  string id = 1;
  string name = 2;
}

// Order represents an order
message Order {
  string id = 1;
  double amount = 2;
}

// Status enum
enum Status {
  UNKNOWN = 0;
  PENDING = 1;
  COMPLETED = 2;
}

// UserService provides user operations
service UserService {
  rpc GetUser(GetUserRequest) returns (User);
  rpc CreateUser(CreateUserRequest) returns (User);
}

// OrderService provides order operations
service OrderService {
  rpc GetOrder(GetOrderRequest) returns (Order);
}

message GetUserRequest { string id = 1; }
message CreateUserRequest { string name = 1; }
message GetOrderRequest { string id = 1; }
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	// Expected: User, Order, GetUserRequest, CreateUserRequest, GetOrderRequest (5 messages)
	// + Status (1 enum)
	// + UserService, OrderService (2 services)
	// + GetUser, CreateUser, GetOrder (3 RPCs)
	// Total: 11 entities
	// 预期共有 11 个实体：5 条消息、1 个枚举、2 个服务和 3 个 RPC。

	entityCounts := map[string]int{
		"message": 0,
		"enum":    0,
		"service": 0,
		"rpc":     0,
	}

	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		entityType, ok := doc.Metadata["trpc_ast_type"].(string)
		if ok {
			entityCounts[entityType]++
		}
	}

	if entityCounts["message"] != 5 {
		t.Errorf("expected 5 messages, got %d", entityCounts["message"])
	}
	if entityCounts["enum"] != 1 {
		t.Errorf("expected 1 enum, got %d", entityCounts["enum"])
	}
	if entityCounts["service"] != 2 {
		t.Errorf("expected 2 services, got %d", entityCounts["service"])
	}
	if entityCounts["rpc"] != 3 {
		t.Errorf("expected 3 RPCs, got %d", entityCounts["rpc"])
	}
}

// TestEmbeddingTextTypeAndFilePath verifies that embedding text uses correct type values
// and file_path format (aligned with trpc-ast-rag conventions).
// 验证嵌入文本中的类型值和文件路径格式符合 trpc-ast-rag 约定。
func TestEmbeddingTextTypeAndFilePath(t *testing.T) {
	protoContent := `syntax = "proto3";
package example.v1;

// User message
message User {
  string id = 1;
}

// Status enum
enum Status {
  UNKNOWN = 0;
}

// UserService service
service UserService {
  rpc GetUser(GetUserRequest) returns (User);
}

message GetUserRequest { string id = 1; }
`

	layout, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Filename: "test.proto", Reader: strings.NewReader(protoContent)})
	if err != nil {
		t.Fatalf("failed to read: %v", err)
	}

	for i := range layout.Blocks {
		doc := &layout.Blocks[i]
		if doc.EmbeddingText == "" {
			t.Errorf("expected embedding text for %s", doc.Metadata["trpc_ast_name"])
			continue
		}

		// Parse embedding text to verify type value
		// 解析嵌入文本以验证类型值。
		var embeddingData map[string]string
		if err := json.Unmarshal([]byte(doc.EmbeddingText), &embeddingData); err != nil {
			t.Errorf("failed to parse embedding text: %v", err)
			continue
		}

		// Verify type values are capitalized (aligned with trpc-ast-rag)
		// 确认类型值按约定大写开头。
		entityType := embeddingData["type"]
		switch entityType {
		case "Message", "Enum", "Service", "RPC":
			// Correct format
			// 正确的格式。
		case "message", "enum", "service", "rpc":
			t.Errorf("type should be capitalized, got: %s", entityType)
		default:
			if entityType != "file" {
				t.Errorf("unexpected type value: %s", entityType)
			}
		}

		// Verify file_path contains the file name
		// 检查文件路径中是否包含文件名。
		if filePath, ok := embeddingData["file_path"]; !ok || filePath == "" {
			t.Errorf("file_path should be present in embedding text")
		} else if filePath != "test.proto" {
			t.Errorf("file_path should be 'test.proto', got: %s", filePath)
		}
	}
}

// TestEmbeddingTextFromFile verifies file_path uses full path when reading from file
// 验证从文件读取时使用完整文件路径。
