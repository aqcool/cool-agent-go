// Package layout builds page-aware blocks for providers with polygon coordinates.
package layout

import (
	"fmt"
	"math"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
)

// Block creates a block with the optional page span and extension metadata.
func Block(kind, text string, span *location.Span, meta map[string]any) extractor.Block {
	if kind == "" || kind == "paragraph" {
		kind = "text"
	}
	b := extractor.Block{Type: extractor.BlockType(kind), Text: text, Metadata: meta}
	if span != nil {
		b.Locations = []location.Span{*span}
	}
	return b
}

// Rectangle expands opposite corners in reading order.
func Rectangle(x, y, right, bottom float64) [][]float64 {
	return [][]float64{{x, y}, {right, y}, {right, bottom}, {x, bottom}}
}

// Span normalizes pixel or thousandth-page points into a normalized page span.
func Span(page int, width, height float64, points [][]float64, thousandths bool) (location.Span, error) {
	x, y := width, height
	if thousandths {
		x, y = 1000, 1000
	}
	if page < 1 || x <= 0 || y <= 0 || len(points) < 2 {
		return location.Span{}, fmt.Errorf("invalid page or polygon")
	}
	bounds := [4]float64{1, 1, 0, 0}
	polygon := make([][2]float64, len(points))
	for i, p := range points {
		if len(p) != 2 {
			return location.Span{}, fmt.Errorf("invalid point %d", i)
		}
		a, b := p[0]/x, p[1]/y
		if math.IsNaN(a) || math.IsNaN(b) || a < -1e-9 || b < -1e-9 || a > 1+1e-9 || b > 1+1e-9 {
			return location.Span{}, fmt.Errorf("point %d outside page", i)
		}
		a, b = min(1, max(0, a)), min(1, max(0, b))
		polygon[i] = [2]float64{a, b}
		bounds[0], bounds[1], bounds[2], bounds[3] = min(bounds[0], a), min(bounds[1], b), max(bounds[2], a), max(bounds[3], b)
	}
	box := [4]float32{float32(bounds[0]), float32(bounds[1]), float32(bounds[2]), float32(bounds[3])}
	return location.Span{Page: page, Box: &box, Polygon: polygon}, nil
}
