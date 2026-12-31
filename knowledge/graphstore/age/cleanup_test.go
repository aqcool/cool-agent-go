package age

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/graph"
)

func TestPruneSharedEvidence(t *testing.T) {
	dsn := os.Getenv("KNOWLEDGE_AGE_TEST_DSN")
	if dsn == "" {
		t.Skip("set KNOWLEDGE_AGE_TEST_DSN to an AGE test database")
	}
	ctx := context.Background()
	name := fmt.Sprintf("prune_%d", time.Now().UnixNano())
	s, err := New(WithClientDSN(dsn), WithGraphName(name))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func() {
		if err := s.withAgeTx(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "SELECT ag_catalog.drop_graph($1, true)", name)
			return err
		}); err != nil {
			t.Error(err)
		}
	}()
	nodes := []*graph.Node{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "r"}, {ID: "other"}, {ID: "shared"}, {ID: "unique"}}
	if err := s.AddNodes(ctx, nodes); err != nil {
		t.Fatal(err)
	}
	if err := s.AddEdges(ctx, []*graph.Edge{
		{FromID: "a", ToID: "r", Type: "SUPPORTS"}, {FromID: "b", ToID: "r", Type: "SUPPORTS"},
		{FromID: "r", ToID: "shared", Type: "SUBJECT"}, {FromID: "r", ToID: "unique", Type: "OBJECT"},
		{FromID: "c", ToID: "other", Type: "SUPPORTS"}, {FromID: "other", ToID: "shared", Type: "OBJECT"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		source string
		want   []string
	}{{"a", nil}, {"b", []string{"r", "unique"}}, {"b", []string{"r", "unique"}}} {
		got, err := s.PruneEvidence(ctx, []string{step.source}, []string{"r"}, []string{"shared", "unique"})
		if err != nil || !slices.Equal(got, step.want) {
			t.Fatalf("remove %s: got %q, %v, want %q", step.source, got, err, step.want)
		}
	}
	if err := s.withAgeTx(ctx, func(tx *sql.Tx) error {
		remaining, err := s.queryNodesByIDs(ctx, tx, []string{"a", "b", "r", "unique", "c", "other", "shared"})
		if err == nil && (len(remaining) != 3 || remaining[0].ID != "c" || remaining[1].ID != "other" || remaining[2].ID != "shared") {
			t.Errorf("unexpected remaining graph %v", remaining)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
