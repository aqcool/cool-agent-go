// Package evidence maps source chunks to graph facts and back.
package evidence

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/graph"
	"github.com/aqcool/cool-agent-go/knowledge/internal/chunk"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Key holds replay data committed with the chunk, never vector metadata.
const Key = chunk.RelationsKey

// Kind distinguishes searchable seeds from source-only nodes.
const (
	Kind     = source.MetaPrefix + "graph_kind"
	Entity   = "entity"
	Relation = "relation"
	Source   = "source"
)

// Validate checks both model output and replayed relations against the source
// chunk. It returns distinct assertions in their original order.
func Validate(facts []graph.Relation, content string) ([]graph.Relation, error) {
	if facts == nil || len(facts) > 32 {
		return nil, errors.New("invalid relation list")
	}
	validName := func(name string) bool {
		return strings.TrimSpace(name) != "" && len(name) <= 512 &&
			!strings.ContainsRune(name, 0) && strings.Contains(content, name)
	}
	unique := make([]graph.Relation, 0, len(facts))
	seen := map[graph.Relation]bool{}
	for _, fact := range facts {
		if !validName(fact.Subject) || !validName(fact.Object) || strings.TrimSpace(fact.Predicate) == "" ||
			len(fact.Predicate) > 256 || strings.ContainsRune(fact.Predicate, 0) {
			return nil, errors.New("invalid or ungrounded relation")
		}
		if !seen[fact] {
			seen[fact] = true
			unique = append(unique, fact)
		}
	}
	return unique, nil
}

// Graph shares directed assertions within the scope. Each chunk contributes
// its own edge, so concurrent upserts never overwrite another source.
func Graph(doc *document.Document, raw any) (*graph.Data, error) {
	facts, ok := raw.([]graph.Relation)
	if !ok {
		// Older chunks contain a JSON string. JSON stores return arrays as []any.
		var data []byte
		if legacy, ok := raw.(string); ok {
			if legacy == "" {
				return nil, nil
			}
			data = []byte(legacy)
		} else {
			var err error
			data, err = json.Marshal(raw)
			if err != nil {
				return nil, err
			}
		}
		if err := json.Unmarshal(data, &facts); err != nil {
			return nil, err
		}
	}
	facts, err := Validate(facts, doc.Content)
	if err != nil || len(facts) == 0 {
		return nil, err
	}
	m := doc.Metadata
	scope := map[string]any{"tenant_id": m["tenant_id"], "knowledge_id": m["knowledge_id"]}
	data := &graph.Data{}
	entities := map[string]string{}
	entity := func(name string) string {
		if id := entities[name]; id != "" {
			return id
		}
		id := fmt.Sprintf("kb:%s:%s:entity:%s", m["tenant_id"], m["knowledge_id"], name)
		entities[name] = id
		meta := maps.Clone(scope)
		meta[Kind] = Entity
		data.Nodes = append(data.Nodes, &graph.Node{ID: id, Name: name, Content: name, Metadata: meta})
		return id
	}
	source := sourceNode(doc)
	for _, f := range facts {
		// NUL is excluded by Validate, so the three fields cannot overlap.
		key := sha256.Sum256([]byte(f.Subject + "\x00" + f.Predicate + "\x00" + f.Object))
		id := fmt.Sprintf("kb:%s:%s:relation:%x", m["tenant_id"], m["knowledge_id"], key)
		meta := maps.Clone(scope)
		meta[Kind] = Relation
		data.Nodes = append(data.Nodes, &graph.Node{ID: id, Name: f.Predicate, Content: f.Subject + " " + f.Predicate + " " + f.Object, Metadata: meta})
		data.Edges = append(data.Edges,
			&graph.Edge{FromID: id, ToID: entity(f.Subject), Type: "SUBJECT"},
			&graph.Edge{FromID: id, ToID: entity(f.Object), Type: "OBJECT"},
		)
		data.Edges = append(data.Edges, &graph.Edge{FromID: source.ID, ToID: id, Type: "SUPPORTS"})
	}
	data.Nodes = append(data.Nodes, source)
	return data, nil
}

func sourceNode(doc *document.Document) *graph.Node {
	m := doc.Metadata
	meta := map[string]any{Kind: Source, "tenant_id": m["tenant_id"], "knowledge_id": m["knowledge_id"], "item_id": m["item_id"], "chunk_id": m["chunk_id"]}
	if parent, ok := m["parent_chunk_id"]; ok {
		meta["parent_chunk_id"] = parent
	}
	return &graph.Node{ID: doc.ID + ":source", Metadata: meta}
}

// Expand follows entity hits to relations, then resolves their source chunks.
// Older indexes link per-chunk facts directly to entities.
func Expand(ctx context.Context, scope store.Scope, seeds []*document.Document, limit int, traverse func(context.Context, *graph.TraverseQuery) (*graph.TraverseResult, error)) ([]*document.Document, error) {
	var out []*document.Document
	var entities, targets []string
	seen := map[string]bool{}
	collect := func(id string, m map[string]any) {
		if !chunk.MatchesScope(m, scope) {
			return
		}
		c := store.Chunk{Scope: scope, ID: chunk.ID(m, "chunk_id"), ItemID: chunk.ID(m, "item_id")}
		if c.ID > 0 && c.ItemID > 0 {
			doc := chunk.Document(c, map[string]any{})
			if parent := chunk.ID(m, "parent_chunk_id"); parent > 0 {
				doc.Metadata["parent_chunk_id"] = strconv.FormatInt(parent, 10)
			}
			out = append(out, doc)
			return
		}
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		if m[Kind] == Relation {
			targets = append(targets, id)
		} else {
			entities = append(entities, id)
		}
	}
	for _, seed := range seeds {
		if seed != nil {
			collect(seed.ID, seed.Metadata)
		}
	}
	walk := func(ids []string, types ...string) error {
		if len(ids) == 0 {
			return nil
		}
		r, err := traverse(ctx, &graph.TraverseQuery{StartIDs: ids, Direction: graph.DirectionIn, EdgeTypes: types, MaxDepth: 1, MaxNodes: limit + len(ids)})
		if err != nil {
			return err
		}
		if r == nil {
			return errors.New("missing graph traversal result")
		}
		for _, node := range r.Nodes {
			if node != nil {
				collect(node.ID, node.Metadata)
			}
		}
		return nil
	}
	if err := walk(entities, "SUBJECT", "OBJECT", "SUPPORTS"); err != nil {
		return nil, err
	}
	if err := walk(targets, "SUPPORTS"); err != nil {
		return nil, err
	}
	return out, nil
}

// IDs reuses the committed graph projection so a retry can recover seed IDs
// even if the graph transaction succeeded and deleting the vectors failed.
func IDs(chunks []store.Chunk) (sources, relations, entities []string, err error) {
	seen := make(map[string]bool)
	for _, c := range chunks {
		raw, parsed := c.Metadata[Key], c.Metadata[ParserKey]
		if raw == nil && parsed == nil {
			continue
		}
		doc := chunk.Document(c, map[string]any{})
		data := &graph.Data{}
		if parsed != nil {
			err = Restore(data, doc, parsed)
		} else {
			data, err = Graph(doc, raw)
		}
		if err != nil {
			return nil, nil, nil, err
		}
		if data == nil {
			continue
		}
		for _, n := range data.Nodes {
			if seen[n.ID] {
				continue
			}
			seen[n.ID] = true
			switch n.Metadata[Kind] {
			case Source:
				sources = append(sources, n.ID)
			case Relation:
				relations = append(relations, n.ID)
			case Entity:
				entities = append(entities, n.ID)
			}
		}
	}
	return sources, relations, entities, nil
}
