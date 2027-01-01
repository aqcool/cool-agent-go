package wiki

import (
	"context"
	"errors"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Config binds page generation to immutable original storage and a registered Markdown parser.
type Config struct {
	Hooks  Hooks
	Save   source.OriginalSaver
	Parser string
}

// Topic describes facts grounded in one passage, or the combined facts of a page.
type Topic struct {
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Aliases []string `json:"aliases,omitempty"`
	Facts   []string `json:"facts"`
}

// Extraction holds the summary and topics of one passage.
type Extraction struct {
	Summary string  `json:"summary,omitempty"`
	Topics  []Topic `json:"topics,omitempty"`
}

// Entry identifies a published page available to the index author.
type Entry struct {
	Slug  string
	Title string
}

// Hooks borrows scope-local inputs. Callbacks must honor cancellation, support
// concurrent tasks and return owned results. Only Extract is required.
type Hooks struct {
	// Extract returns a summary and grounded topics for one source passage.
	Extract func(context.Context, store.Scope, string) (Extraction, error)
	// Resolve returns one candidate title or an empty string for a new topic.
	Resolve func(context.Context, store.Scope, Topic, []string) (string, error)
	// Merge renders Markdown and flags contradictions for review.
	Merge func(context.Context, store.Scope, Topic) (markdown string, conflict bool, err error)
	// BuildIndex supplies an optional introduction. The library adds the directory.
	BuildIndex func(context.Context, store.Scope, []Entry) (string, error)
}

// Render combines the supplied facts into one page. Without a model it
// preserves each fact as a bullet. Empty model output is rejected.
func Render(ctx context.Context, s store.Scope, h Hooks, t Topic) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if strings.TrimSpace(t.Title) == "" || len(t.Facts) == 0 {
		return "", false, errors.New("wiki: empty topic")
	}
	if h.Merge == nil {
		return "# " + t.Title + "\n\n- " + strings.Join(t.Facts, "\n- "), false, nil
	}
	body, conflict, err := h.Merge(ctx, s, t)
	if err == nil && strings.TrimSpace(body) == "" {
		err = errors.New("wiki: empty page")
	}
	return body, conflict, err
}

// Index renders a directory from ordered, visible pages. The introduction is optional.
func Index(ctx context.Context, s store.Scope, h Hooks, entries []Entry) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Index\n\n")
	if h.BuildIndex != nil {
		intro, err := h.BuildIndex(ctx, s, entries)
		if err != nil {
			return "", err
		}
		b.WriteString(intro + "\n\n")
	}
	escape := strings.NewReplacer("[", "(", "]", ")", "\n", " ", "\r", " ", "|", " ")
	for _, e := range entries {
		if !validSlug(e.Slug) {
			return "", errors.New("wiki: invalid index target")
		}
		b.WriteString("- [[" + e.Slug + "|" + escape.Replace(e.Title) + "]]\n")
	}
	return b.String(), nil
}
