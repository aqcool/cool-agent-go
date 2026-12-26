// Package loader contains internal helper utilities for concurrent knowledge
// base loading. These helpers are internal-only and not part of the public
// API.
// 提供知识库并发加载的内部工具，不属于公开 API。
package loader

import "github.com/aqcool/cool-agent-go/log"

// This file provides Stats, a small helper to collect document-size statistics.
// 本文件提供文档大小统计工具。

// Stats tracks statistics for document sizes during a load run.
// It is shared by both source-level and load-level reporting paths.
// 记录单次加载的文档大小统计，供来源级和加载级报告共用。
type Stats struct {
	TotalDocs  int   `desc:"文档总数"`
	TotalSize  int   `desc:"文档总大小"`
	MinSize    int   `desc:"最小文档大小"`
	MaxSize    int   `desc:"最大文档大小"`
	bucketCnts []int `desc:"各区间的文档计数"`
}

// NewStats returns a Stats initialised for the provided buckets.
// 按指定分桶初始化统计对象。
func NewStats(buckets []int) *Stats {
	// Initialise with max-int for MinSize.
	// 用最大整数初始化最小值。
	maxInt := int(^uint(0) >> 1)
	return &Stats{
		MinSize:    maxInt,
		bucketCnts: make([]int, len(buckets)+1),
	}
}

// Add records the size of a document.
// 记录一篇文档的大小。
func (s *Stats) Add(size int, buckets []int) {
	s.TotalDocs++
	s.TotalSize += size
	if size < s.MinSize {
		s.MinSize = size
	}
	if size > s.MaxSize {
		s.MaxSize = size
	}

	placed := false
	for i, upper := range buckets {
		if size < upper {
			s.bucketCnts[i]++
			placed = true
			break
		}
	}
	if !placed {
		s.bucketCnts[len(s.bucketCnts)-1]++
	}
}

// Avg returns the average document size.
// 返回平均文档大小。
func (s *Stats) Avg() float64 {
	if s.TotalDocs == 0 {
		return 0
	}
	return float64(s.TotalSize) / float64(s.TotalDocs)
}

// Log outputs the collected statistics.
// 输出已收集的统计信息。
func (s *Stats) Log(buckets []int) {
	log.Infof(
		"Document statistics - total: %d, avg: %.1f B, min: %d B, max: %d B",
		s.TotalDocs, s.Avg(), s.MinSize, s.MaxSize,
	)

	lower := 0
	for i, upper := range buckets {
		if s.bucketCnts[i] == 0 {
			lower = upper
			continue
		}
		log.Infof("  [%d, %d): %d document(s)", lower, upper,
			s.bucketCnts[i])
		lower = upper
	}

	lastCnt := s.bucketCnts[len(s.bucketCnts)-1]
	if lastCnt > 0 {
		log.Infof("  [>= %d]: %d document(s)", buckets[len(buckets)-1],
			lastCnt)
	}
}
