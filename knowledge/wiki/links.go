package wiki

import (
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var wikiLink = regexp.MustCompile(`\[\[([^\[\]\r\n]+)\]\]`)

// Only inspect Markdown prose. Code samples containing wiki syntax are not links.
func walkLinks(markdown string, visit func(start, end int, target, label string)) {
	data := []byte(markdown)
	root := goldmark.DefaultParser().Parse(text.NewReader(data))
	_ = ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		switch n.Kind() {
		case ast.KindCodeSpan, ast.KindCodeBlock, ast.KindFencedCodeBlock, ast.KindHTMLBlock:
			return ast.WalkSkipChildren, nil
		case ast.KindText:
			// Goldmark can split brackets into adjacent text nodes.
			if prev := n.PreviousSibling(); prev != nil && prev.Kind() == ast.KindText {
				return ast.WalkContinue, nil
			}
			start := n.(*ast.Text).Segment.Start
			for n.NextSibling() != nil && n.NextSibling().Kind() == ast.KindText {
				n = n.NextSibling()
			}
			end := n.(*ast.Text).Segment.Stop
			for _, m := range wikiLink.FindAllStringSubmatchIndex(markdown[start:end], -1) {
				target, label, hasLabel := strings.Cut(markdown[start+m[2]:start+m[3]], "|")
				target, _, _ = strings.Cut(target, "#")
				target = strings.TrimSpace(target)
				if !hasLabel {
					label = target
				}
				if validSlug(target) {
					visit(start+m[0], start+m[1], target, label)
				}
			}
		}
		return ast.WalkContinue, nil
	})
}

func pageLinks(markdown string) []string {
	var links []string
	seen := map[string]bool{}
	walkLinks(markdown, func(_, _ int, target, _ string) {
		if !seen[target] {
			seen[target] = true
			links = append(links, target)
		}
	})
	return links
}

// CleanLinks replaces links outside the supplied directory with their labels.
// It preserves code samples and does not edit the target set.
func CleanLinks(markdown string, targets map[string]bool) string {
	var b strings.Builder
	last := 0
	walkLinks(markdown, func(start, end int, target, label string) {
		if !targets[target] {
			b.WriteString(markdown[last:start])
			b.WriteString(label)
			last = end
		}
	})
	if last == 0 {
		return markdown
	}
	b.WriteString(markdown[last:])
	return b.String()
}
