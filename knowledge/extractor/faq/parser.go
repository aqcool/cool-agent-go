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
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

// Parser accepts UTF-8 JSON entries or CSV, up to 32 MiB. CSV tables use
// standard_question, answers and optional similar_questions and negative_questions
// headers. Each recognized column may appear once, including its Chinese aliases.
// Blank rows and unrelated columns are ignored. Multiple values occupy separate
// lines in a cell.
type Parser struct {
	// Spreadsheet optionally parses XLSX into table blocks with the same headers.
	// Only a block with ContinuedFrom and no header can inherit earlier columns.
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
	return p.parse(ctx, in, false)
}

// ParseStrict reads the same inputs as Parse but rejects unrecognized CSV
// and XLSX columns. JSON input and headerless continuations are unchanged.
func (p Parser) ParseStrict(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	return p.parse(ctx, in, true)
}

func (p Parser) parse(ctx context.Context, in extractor.Input, strict bool) (*extractor.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readOriginal(in)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(in.Filename))
	xlsx := ext == ".xlsx" || in.ContentType == "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	csvFile := ext == ".csv" || strings.HasPrefix(in.ContentType, "text/csv")
	if !xlsx {
		if !utf8.Valid(data) {
			return nil, errors.New("faq: decode original: invalid UTF-8")
		}
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	}
	var entries []extractor.FAQ
	switch {
	case xlsx:
		if ext != ".xlsx" {
			in.Filename += ".xlsx"
		}
		in.Reader = bytes.NewReader(data)
		entries, err = p.spreadsheetEntries(ctx, in, strict)
	case csvFile:
		entries, err = csvEntries(ctx, csv.NewReader(bytes.NewReader(data)), strict)
	case bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")):
		entries = make([]extractor.FAQ, 1)
		err = json.Unmarshal(data, &entries[0])
	default:
		err = json.Unmarshal(data, &entries)
	}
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
		if !xlsx && !csvFile {
			if err := Normalize(e); err != nil {
				return nil, fmt.Errorf("faq: entry %d: %w", i+1, err)
			}
		}
		doc.Blocks = append(doc.Blocks, extractor.Block{ID: strconv.Itoa(i + 1), Type: extractor.BlockFAQ, FAQ: e})
	}
	return doc, nil
}

func readOriginal(in extractor.Input) ([]byte, error) {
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
	return data, nil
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

type columns map[string]int

func readHeader(row []string, strict bool) (columns, error) {
	cols := columns{}
	for i, cell := range row {
		name := strings.TrimSpace(cell)
		switch name {
		case "标准问", "标准问题":
			name = "standard_question"
		case "答案":
			name = "answers"
		case "相似问", "相似问题":
			name = "similar_questions"
		case "反例", "反例问题":
			name = "negative_questions"
		case "standard_question", "answers", "similar_questions", "negative_questions":
		default:
			if strict {
				return nil, fmt.Errorf("unknown header %q in column %d", name, i+1)
			}
			continue
		}
		if prev, ok := cols[name]; ok {
			return nil, fmt.Errorf("duplicate header %s in columns %d and %d", name, prev+1, i+1)
		}
		cols[name] = i
	}
	for _, name := range []string{"standard_question", "answers"} {
		if _, ok := cols[name]; !ok {
			return nil, fmt.Errorf("missing header %s", name)
		}
	}
	return cols, nil
}

func (c columns) entry(row []string) (extractor.FAQ, error) {
	var e extractor.FAQ
	for name, i := range c {
		if i >= len(row) {
			continue
		}
		switch name {
		case "standard_question":
			e.StandardQuestion = row[i]
		case "answers":
			e.Answers = strings.Split(row[i], "\n")
		case "similar_questions":
			e.SimilarQuestions = strings.Split(row[i], "\n")
		case "negative_questions":
			e.NegativeQuestions = strings.Split(row[i], "\n")
		}
	}
	err := Normalize(&e)
	return e, err
}

func blank(row []string) bool {
	return !slices.ContainsFunc(row, func(s string) bool { return strings.TrimSpace(s) != "" })
}

func csvEntries(ctx context.Context, r *csv.Reader, strict bool) ([]extractor.FAQ, error) {
	var entries []extractor.FAQ
	var cols columns
	r.ReuseRecord = true
	r.FieldsPerRecord = -1
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := r.Read()
		if err == io.EOF {
			return entries, nil
		}
		if (err == nil || errors.Is(err, csv.ErrFieldCount)) && blank(row) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if cols == nil {
			r.FieldsPerRecord = len(row)
			cols, err = readHeader(row, strict)
		} else {
			var e extractor.FAQ
			e, err = cols.entry(row)
			entries = append(entries, e)
		}
		if err != nil {
			line, _ := r.FieldPos(0)
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
	}
}

func (p Parser) spreadsheetEntries(ctx context.Context, in extractor.Input, strict bool) ([]extractor.FAQ, error) {
	if p.Spreadsheet == nil {
		return nil, errors.New("missing spreadsheet parser")
	}
	doc, err := p.Spreadsheet.Parse(ctx, in)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("missing spreadsheet layout")
	}
	var entries []extractor.FAQ
	headers := map[string]columns{}
	for i, b := range doc.Blocks {
		if b.Table == nil {
			continue
		}
		position := fmt.Sprintf("block %d", i+1)
		if len(b.Locations) > 0 {
			position = fmt.Sprintf("sheet %d %s", b.Locations[0].Page, b.Locations[0].Range)
		}
		var cols columns
		if b.Table.HeaderRows == 0 {
			cols = headers[b.ContinuedFrom]
		}
		for j, row := range b.Table.Rows {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if blank(row) {
				continue
			}
			if cols == nil {
				cols, err = readHeader(row, strict)
				if err != nil {
					return nil, fmt.Errorf("%s row %d: %w", position, j+1, err)
				}
				continue
			}
			e, err := cols.entry(row)
			if err != nil {
				return nil, fmt.Errorf("%s row %d: %w", position, j+1, err)
			}
			entries = append(entries, e)
		}
		if b.ID != "" {
			headers[b.ID] = cols
		}
	}
	return entries, nil
}
