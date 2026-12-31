package evidence

import (
	"encoding/json"
	"errors"
	"maps"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// ParserKey holds a fragment of a parser-supplied graph for index retries.
const ParserKey = chunk.ParserGraphKey
const blockKey = source.MetaPrefix + "graph_block"

// MarkBlocks carries matching node IDs through chunking without changing the saved layout.
func MarkBlocks(layout *extractor.Document) *extractor.Document {
	ids := map[string]bool{}
	for _, n := range layout.Graph.Nodes {
		if n != nil && n.ID != "" {
			ids[n.ID] = true
		}
	}
	copyDoc := *layout
	copyDoc.Blocks = append([]extractor.Block(nil), layout.Blocks...)
	for i, b := range copyDoc.Blocks {
		if !ids[b.ID] {
			continue
		}
		meta := map[string]any{}
		maps.Copy(meta, b.Metadata)
		meta[blockKey] = b.ID
		copyDoc.Blocks[i].Metadata = meta
	}
	return &copyDoc
}

type fragment struct {
	UseContent bool          `json:"use_content,omitempty"`
	Nodes      []*graph.Node `json:"nodes,omitempty"`
	Edges      []*graph.Edge `json:"edges,omitempty"`
	Target     string        `json:"target,omitempty"`
}

// Prepare distributes the snapshot across the item's chunks. Edges can cross
// page boundaries, so replay gathers the entire graph before inserting edges.
func Prepare(specs []store.ChunkSpec, data *graph.Data) error {
	if data == nil {
		for i, s := range specs {
			if s.Metadata[ParserKey] != nil || s.Metadata[Key] != nil || s.Metadata[blockKey] != nil {
				m := maps.Clone(s.Metadata)
				delete(m, ParserKey)
				delete(m, Key)
				delete(m, blockKey)
				specs[i].Metadata = m
			}
		}
		return nil
	}
	parts, ids, err := partition(specs, data)
	if err != nil {
		return err
	}
	for i, s := range specs {
		m := maps.Clone(s.Metadata)
		id, _ := m[blockKey].(string)
		delete(m, blockKey)
		delete(m, ParserKey)
		delete(m, Key)
		part := parts[i]
		if ids[id] && s.Type != store.ChunkTypeParent {
			part.Target = id
		}
		if len(part.Nodes)+len(part.Edges) > 0 || part.Target != "" {
			if m == nil {
				m = store.Metadata{}
			}
			m[ParserKey] = part
		}
		specs[i].Metadata = m
	}
	return nil
}

func partition(specs []store.ChunkSpec, data *graph.Data) ([]fragment, map[string]bool, error) {
	parts := make([]fragment, len(specs))
	owner := map[string]int{}
	for i, s := range specs {
		id, _ := s.Metadata[blockKey].(string)
		if id != "" && s.Type != store.ChunkTypeParent {
			owner[id] = i
		}
	}
	ids := map[string]bool{}
	for i, n := range data.Nodes {
		if n == nil || n.ID == "" {
			return nil, nil, errors.New("invalid parser graph node")
		}
		ids[n.ID] = true
		index, matched := owner[n.ID]
		if !matched {
			index = i % len(parts)
		}
		part := &parts[index]
		// A code symbol usually has exactly the same text as its chunk.
		if matched && n.Content == specs[index].Content {
			copyNode := *n
			copyNode.Content = ""
			n = &copyNode
			part.UseContent = true
		}
		part.Nodes = append(part.Nodes, n)
	}
	for i, e := range data.Edges {
		if e == nil || e.FromID == "" || e.ToID == "" || e.Type == "" {
			return nil, nil, errors.New("invalid parser graph edge")
		}
		index, ok := owner[e.FromID]
		if !ok {
			index = i % len(parts)
		}
		part := &parts[index]
		part.Edges = append(part.Edges, e)
	}
	return parts, ids, nil
}

// Restore appends committed graph data, deriving scope and source IDs only
// from the owning chunk. Caller-supplied parser nodes remain untouched.
func Restore(data *graph.Data, doc *document.Document, raw any) error {
	part, ok := raw.(fragment)
	if !ok {
		b, err := json.Marshal(raw)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &part); err != nil {
			return err
		}
	}
	for _, n := range part.Nodes {
		if n == nil || n.ID == "" {
			return errors.New("invalid stored graph node")
		}
		node := *n
		if part.UseContent && n.ID == part.Target {
			node.Content = doc.Content
		}
		m := map[string]any{}
		maps.Copy(m, n.Metadata)
		delete(m, "chunk_id")
		delete(m, "item_id")
		delete(m, "parent_chunk_id")
		m["tenant_id"], m["knowledge_id"] = doc.Metadata["tenant_id"], doc.Metadata["knowledge_id"]
		m[Kind] = Entity
		node.Metadata = m
		data.Nodes = append(data.Nodes, &node)
	}
	data.Edges = append(data.Edges, part.Edges...)
	if part.Target != "" || len(part.Nodes) != 0 {
		src := sourceNode(doc)
		data.Nodes = append(data.Nodes, src)
		if part.Target != "" {
			data.Edges = append(data.Edges, &graph.Edge{FromID: src.ID, ToID: part.Target, Type: "SUPPORTS"})
		}
		// Unmatched structural nodes need ownership without becoming search hits.
		for _, n := range part.Nodes {
			if n.ID != part.Target {
				data.Edges = append(data.Edges, &graph.Edge{FromID: src.ID, ToID: n.ID, Type: "OWNS"})
			}
		}
	}
	return nil
}
