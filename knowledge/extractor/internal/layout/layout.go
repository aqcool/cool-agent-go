// Package layout builds page-aware blocks for providers with polygon coordinates.
package layout

import (
	"fmt"
	"math"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

// Block preserves the provider's reading order and normalized page location.
func Block(kind, text string, loc, meta map[string]any) extractor.Block {
	if kind == "" || kind == "paragraph" {
		kind = "text"
	}
	if meta == nil {
		meta = map[string]any{}
	}
	meta["layout"] = loc
	b := extractor.Block{Type: extractor.BlockType(kind), Text: text, Metadata: meta}
	if page, _ := loc["page"].(int); page > 0 {
		b.Regions = []extractor.Region{{Page: page}}
	}
	return b
}

// Rectangle expands opposite corners in reading order.
func Rectangle(x, y, right, bottom float64) [][]float64 {
	return [][]float64{{x, y}, {right, y}, {right, bottom}, {x, bottom}}
}

// Coordinate normalizes either pixel or thousandth-page points without mutating the input.
func Coordinate(page int, w, h float64, points [][]float64, thousandths bool) (map[string]any, error) {
	x, y := w, h
	if thousandths {
		x, y = 1000, 1000
	}
	if page < 1 || x <= 0 || y <= 0 || len(points) < 2 {
		return nil, fmt.Errorf("invalid page or polygon")
	}
	bounds := []float64{1, 1, 0, 0}
	poly := make([][]float64, len(points))
	for i, p := range points {
		if len(p) != 2 {
			return nil, fmt.Errorf("invalid point %d", i)
		}
		a, b := p[0]/x, p[1]/y
		if math.IsNaN(a) || math.IsNaN(b) || a < -1e-9 || b < -1e-9 || a > 1+1e-9 || b > 1+1e-9 {
			return nil, fmt.Errorf("point %d outside page", i)
		}
		a, b = min(1, max(0, a)), min(1, max(0, b))
		poly[i] = []float64{a, b}
		bounds[0], bounds[1], bounds[2], bounds[3] = min(bounds[0], a), min(bounds[1], b), max(bounds[2], a), max(bounds[3], b)
	}
	v := map[string]any{"coordinate_system": "page-normalized", "origin": "top-left", "unit": "ratio", "page": page, "polygon": poly, "bounds": bounds}
	if w > 0 && h > 0 {
		v["page_size"] = map[string]float64{"width": w, "height": h}
	}
	return v, nil
}
