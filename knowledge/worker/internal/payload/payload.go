// Package payload defines the shared queue representation of a knowledge task.
package payload

import (
	"encoding/json"
	"errors"

	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/worker"
)

// Encode IDs as strings so JSON intermediaries cannot round int64 IDs.
// A missing tenant must remain distinguishable from an explicit tenant zero.
type message struct {
	TenantID    *int64          `json:"tenant_id,string"`
	KnowledgeID int64           `json:"knowledge_id,string"`
	ItemID      int64           `json:"item_id,string,omitempty"`
	Type        worker.TaskType `json:"type"`
	SourceKey   string          `json:"source_key,omitempty"`
	Input       string          `json:"input,omitempty"`
}

// Encode validates a task before submission.
func Encode(t worker.Task) (json.RawMessage, error) {
	m := message{TenantID: &t.Scope.TenantID, KnowledgeID: t.Scope.KnowledgeID,
		ItemID: t.ItemID, Type: t.Type, SourceKey: t.SourceKey, Input: t.Input}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// Decode validates a received message before handing it to the consumer.
func Decode(data []byte) (worker.Task, error) {
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		return worker.Task{}, errors.New("invalid knowledge task payload")
	}
	if m.TenantID == nil {
		return worker.Task{}, errors.New("missing knowledge task tenant")
	}
	t := worker.Task{
		Scope:  store.Scope{TenantID: *m.TenantID, KnowledgeID: m.KnowledgeID},
		ItemID: m.ItemID, Type: m.Type, SourceKey: m.SourceKey, Input: m.Input,
	}
	if err := t.Validate(); err != nil {
		return worker.Task{}, err
	}
	return t, nil
}
