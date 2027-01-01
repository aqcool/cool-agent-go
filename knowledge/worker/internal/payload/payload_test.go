package payload_test

import (
	"math"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
	"github.com/aqcool/cool-agent-go/knowledge/worker/internal/payload"
)

func TestQueueMessage(t *testing.T) {
	task := worker.Task{Scope: store.Scope{TenantID: 0, KnowledgeID: math.MaxInt64}, ItemID: 9007199254740993, Type: worker.ItemIngest}
	data, err := payload.Encode(task)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"tenant_id":"0","knowledge_id":"9223372036854775807","item_id":"9007199254740993","type":"item.ingest"}`
	if string(data) != want {
		t.Fatalf("unexpected queue payload %s", data)
	}
	if got, err := payload.Decode(data); err != nil || got != task {
		t.Fatalf("round trip got %+v, %v", got, err)
	}
	data = []byte(`{"knowledge_id":"1","item_id":"2","type":"item.ingest"}`)
	if _, err := payload.Decode(data); err == nil {
		t.Fatal("missing tenant treated as tenant zero")
	}
}

func TestInvalidTask(t *testing.T) {
	s := store.Scope{KnowledgeID: 1}
	for _, input := range []worker.Task{
		{Type: worker.ItemIngest, ItemID: 1},
		{Type: worker.ItemIngest, Scope: s, ItemID: -1},
		{Type: worker.SourceIngest, Scope: s, SourceKey: "key", Input: "null"},
		{Type: worker.SourceIngest, Scope: s, SourceKey: "key", Input: "{"},
		{Type: worker.SourceIngest, Scope: s, SourceKey: " ", Input: "{}"},
		{Type: worker.SourceIngest, Scope: s, SourceKey: "key", Input: "{}", ItemID: 1},
		{Type: worker.ItemIngest, Scope: s, SourceKey: "key", ItemID: 1},
		{Type: worker.Cleanup, Scope: s, ItemID: -1},
		{Type: worker.Cleanup, Scope: s, SourceKey: "key"},
		{Type: worker.Cleanup, Scope: s, Input: "{}"},
		{Type: "unknown", Scope: s, ItemID: 1},
		{Type: worker.Maintain, Scope: s, ItemID: 1},
		{Type: worker.Audit, Scope: s, SourceKey: "faq"},
		{Type: worker.Restore, Scope: s, Input: "history:id"},
		{Type: worker.Restore, Scope: s, ItemID: 1, Input: "db://forged"},
	} {
		if _, err := payload.Encode(input); err == nil {
			t.Fatalf("accepted invalid task %+v", input)
		}
	}
}
