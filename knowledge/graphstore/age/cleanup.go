package age

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/aqcool/cool-agent-go/knowledge/graphstore"
)

var _ graphstore.EvidencePruner = (*Store)(nil)

// PruneEvidence detaches the supplied sources and prunes unsupported relations
// before their entities in one transaction. Already absent seeds are returned
// as well, so their vector deletion can be retried.
func (s *Store) PruneEvidence(ctx context.Context, sources, relations, entities []string) ([]string, error) {
	var removed []string
	err := s.withLockedAgeTx(ctx, func(tx *sql.Tx) error {
		drop := func(ids []string) error {
			if len(ids) == 0 {
				return nil
			}
			return s.execCypher(ctx, tx, fmt.Sprintf(
				"MATCH (n:%s) WHERE n.id IN %s DETACH DELETE n", nodeLabel, cypherValue(ids)))
		}
		if err := drop(sources); err != nil {
			return err
		}
		for _, ids := range [][]string{relations, entities} {
			if len(ids) == 0 {
				continue
			}
			// Edges within the same parser snapshot may form cycles.
			query := fmt.Sprintf("MATCH (p)-[]->(n:%s) WHERE n.id IN %[2]s AND NOT (p.id IN %[2]s) RETURN DISTINCT n.id", nodeLabel, cypherValue(ids))
			rows, err := tx.QueryContext(ctx, s.cypherSQL(query, "id agtype"))
			if err != nil {
				return fmt.Errorf("age: query remaining evidence: %w", err)
			}
			keep := make(map[string]bool)
			for rows.Next() {
				var raw string
				if err := rows.Scan(&raw); err != nil {
					rows.Close()
					return err
				}
				keep[parseAgString(raw)] = true
			}
			if err := rows.Err(); err != nil {
				return err
			}
			start := len(removed)
			for _, id := range ids {
				if !keep[id] {
					removed = append(removed, id)
				}
			}
			if err := drop(removed[start:]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return removed, nil
}
