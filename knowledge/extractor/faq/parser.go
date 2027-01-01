// Package faq reads structured question and answer entries for knowledge ingestion.
package faq

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

// Parser accepts UTF-8 JSON entries or CSV, up to 32 MiB. CSV tables use
// standard_question, answers and optional similar_questions and negative_questions
// headers. Multiple values occupy separate lines in a cell.
type Parser struct {
	// Spreadsheet optionally parses XLSX into table blocks with the same headers.
	// Its owner provides a concurrency-safe parser with appropriate resource limits.
	Spreadsheet extractor.Parser
}

// SupportedFormats returns candidate extensions for explicitly selected FAQ imports.
func (p Parser) SupportedFormats() []string {
	formats := []string{".json", ".csv"}
	if p.Spreadsheet != nil {
		formats = append(formats, ".xlsx")
	}
	return formats
}

// Parse preserves answer order and rejects conflicting questions within an entry.
// It leaves the original reader open and returns no partial layout on failure.
func (p Parser) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const limit = 32 << 20
	if in.Reader == nil || in.Size < 0 || in.Size > limit {
		return nil, errors.New("faq: invalid reader or size")
	}
	data, err := io.ReadAll(io.LimitReader(in.Reader, limit+1))
	if err != nil {
		return nil, fmt.Errorf("faq: read original: %w", err)
	}
	if len(data) > limit {
		return nil, errors.New("faq: original exceeds 32 MiB")
	}
	entries, err := p.decode(ctx, in, data)
	if err != nil {
		return nil, fmt.Errorf("faq: decode original: %w", err)
	}
	if len(entries) == 0 {
		return nil, errors.New("faq: no entries")
	}
	doc := &extractor.Document{}
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e := &entries[i]
		if err := Normalize(e); err != nil {
			return nil, fmt.Errorf("faq: entry %d: %w", i+1, err)
		}
		doc.Blocks = append(doc.Blocks, extractor.Block{ID: strconv.Itoa(i + 1), Type: extractor.BlockFAQ, FAQ: e})
	}
	return doc, nil
}

func uniqueQuestions(values []string, seen map[string]bool) []string {
	out := values[:0]
	for _, v := range values {
		v = strings.TrimSpace(v)
		key := strings.ToLower(v)
		if v != "" && !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	return out
}

// Normalize trims an owned entry in place, deduplicates questions and checks
// for missing answers and contradictory exclusions. On error discard the entry.
func Normalize(e *extractor.FAQ) error {
	if e == nil {
		return errors.New("nil FAQ entry")
	}
	e.StandardQuestion = strings.TrimSpace(e.StandardQuestion)
	positive := map[string]bool{strings.ToLower(e.StandardQuestion): true}
	e.SimilarQuestions = uniqueQuestions(e.SimilarQuestions, positive)
	e.NegativeQuestions = uniqueQuestions(e.NegativeQuestions, map[string]bool{})
	for _, q := range e.NegativeQuestions {
		if positive[strings.ToLower(q)] {
			return errors.New("conflicting questions")
		}
	}
	answers := e.Answers[:0]
	for _, answer := range e.Answers {
		if answer = strings.TrimSpace(answer); answer != "" {
			answers = append(answers, answer)
		}
	}
	e.Answers = answers
	if e.StandardQuestion == "" || len(e.Answers) == 0 {
		return errors.New("missing standard question or answer")
	}
	return nil
}

func (p Parser) decode(ctx context.Context, in extractor.Input, data []byte) ([]extractor.FAQ, error) {
	var entries []extractor.FAQ
	ext := strings.ToLower(filepath.Ext(in.Filename))
	if ext == ".xlsx" || in.ContentType == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		if p.Spreadsheet == nil {
			return nil, errors.New("missing spreadsheet parser")
		}
		in.Reader = bytes.NewReader(data)
		doc, err := p.Spreadsheet.Parse(ctx, in)
		if err != nil {
			return nil, err
		}
		if doc == nil {
			return nil, errors.New("missing spreadsheet layout")
		}
		for _, block := range doc.Blocks {
			if block.Table == nil {
				continue
			}
			rows, err := fromRows(block.Table.Rows)
			if err != nil {
				return nil, err
			}
			entries = append(entries, rows...)
		}
		return entries, nil
	}
	if !utf8.Valid(data) {
		return nil, errors.New("invalid UTF-8")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if ext == ".csv" || strings.HasPrefix(in.ContentType, "text/csv") {
		rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil {
			return nil, err
		}
		return fromRows(rows)
	}
	var err error
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		entries = make([]extractor.FAQ, 1)
		err = json.Unmarshal(data, &entries[0])
	} else {
		err = json.Unmarshal(data, &entries)
	}
	return entries, err
}

func fromRows(rows [][]string) ([]extractor.FAQ, error) {
	if len(rows) < 2 {
		return nil, errors.New("missing FAQ rows")
	}
	var out []extractor.FAQ
	for _, row := range rows[1:] {
		var entry extractor.FAQ
		for i, name := range rows[0] {
			if i >= len(row) {
				break
			}
			values := strings.Split(row[i], "\n")
			switch strings.TrimSpace(name) {
			case "standard_question", "标准问", "标准问题":
				entry.StandardQuestion = row[i]
			case "answers", "答案":
				entry.Answers = values
			case "similar_questions", "相似问", "相似问题":
				entry.SimilarQuestions = values
			case "negative_questions", "反例", "反例问题":
				entry.NegativeQuestions = values
			}
		}
		out = append(out, entry)
	}
	return out, nil
}
