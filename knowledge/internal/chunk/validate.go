package chunk

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Validate checks index order, parent links, content and locations after transformation.
func Validate(specs []store.ChunkSpec) error {
	parents := map[int]bool{}
	for i, s := range specs {
		if s.Index != i || strings.TrimSpace(s.Content) == "" {
			return fmt.Errorf("invalid chunk at index %d", i)
		}
		if s.Type == store.ChunkTypeParent {
			if s.ParentIndex != nil {
				return fmt.Errorf("nested parent at index %d", i)
			}
			parents[i] = false
		}
		if p := s.ParentIndex; p != nil {
			if _, ok := parents[*p]; !ok {
				return fmt.Errorf("invalid parent at index %d", i)
			}
			parents[*p] = true
		}
		for _, span := range s.Locations {
			if !ValidRange(span.StartByte, span.EndByte) || !ValidRange(span.StartMS, span.EndMS) {
				return fmt.Errorf("invalid location at index %d", i)
			}
			if span.Page < 0 || span.Page == 0 && (span.Box != nil || span.Range != "" || len(span.Polygon) > 0) {
				return fmt.Errorf("invalid page at index %d", i)
			}
			if span.Box != nil && (!validBox(*span.Box) || span.Page == 0) {
				return fmt.Errorf("invalid box at index %d", i)
			}
			if len(span.Polygon) > 0 && span.Page == 0 {
				return fmt.Errorf("invalid page at index %d", i)
			}
			for _, point := range span.Polygon {
				if math.IsNaN(point[0]) || math.IsNaN(point[1]) || point[0] < 0 || point[0] > 1 || point[1] < 0 || point[1] > 1 {
					return fmt.Errorf("invalid polygon at index %d", i)
				}
			}
		}
	}
	for _, used := range parents {
		if !used {
			return errors.New("parent chunk without children")
		}
	}
	return nil
}

// ValidRange checks an optional half-open location interval.
func ValidRange(start, end *int64) bool {
	return start == nil && end == nil || start != nil && end != nil && *start >= 0 && *start < *end
}

func validBox(box [4]float32) bool {
	for _, value := range box {
		v := float64(value)
		if math.IsNaN(v) || v < 0 || v > 1 {
			return false
		}
	}
	return box[0] < box[2] && box[1] < box[3]
}
