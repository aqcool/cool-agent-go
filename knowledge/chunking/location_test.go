package chunking

import (
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/stretchr/testify/require"
)

func TestChunkLocationsPreserveSourceSpans(t *testing.T) {
	box := [4]float32{0.1, 0.2, 0.5, 0.6}
	polygon := [][2]float64{{0.1, 0.2}, {0.5, 0.2}, {0.5, 0.6}, {0.1, 0.6}}
	doc := &extractor.Document{
		Pages: []extractor.Page{{Width: 800, Height: 1200, Rotation: 90}},
		Blocks: []extractor.Block{
			{ID: "a", Type: extractor.BlockText, Text: "first", Locations: []location.Span{
				{Page: 1, Box: &box, Polygon: polygon, Range: "A1:B2"},
				{Page: 2},
			}},
			{ID: "b", Type: extractor.BlockText, Text: "second", Locations: []location.Span{{Page: 3, Box: &box}}},
		},
	}
	got, err := Chunk(context.Background(), doc, nil)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, []location.Span{
		{BlockID: "a", Page: 1, Box: &box, Polygon: polygon, Range: "A1:B2"},
		{BlockID: "a", Page: 2},
	}, got[0].Locations)
	require.Equal(t, []location.Span{{BlockID: "b", Page: 3, Box: &box}}, got[1].Locations)
}
