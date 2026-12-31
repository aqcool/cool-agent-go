package chunk

import (
	"errors"
	"fmt"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Validate checks index order, parent links, content and locators after transformation.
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
		loc := s.Locator
		if !ValidRange(loc.StartByte, loc.EndByte) || !ValidRange(loc.StartMS, loc.EndMS) {
			return fmt.Errorf("invalid locator at index %d", i)
		}
		for _, page := range s.Locator.Pages {
			if page.Page <= 0 {
				return fmt.Errorf("invalid page at index %d", i)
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

// ValidRange checks an optional half-open locator interval.
func ValidRange(start, end *int64) bool {
	return start == nil && end == nil || start != nil && end != nil && *start >= 0 && *start < *end
}
