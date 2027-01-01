package wiki_test

import (
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
	"github.com/stretchr/testify/require"
)

func TestPageMetadata(t *testing.T) {
	doc := &extractor.Document{Blocks: []extractor.Block{
		{Text: "# 退款\n[[help/pay|支付]] [[help/pay#链接]]"},
		{Type: extractor.BlockCode, Text: "[[code]]"},
		{Text: "[[help/shipping]] [[help/pay]]\n\n`[[sample]]`\n\n```\n[[example]]\n```"},
	}}
	p, err := wiki.PageMetadata("help/billing/refunds", doc)
	require.NoError(t, err)
	require.Equal(t, "help/billing", p.Set["wiki_parent"])
	require.Equal(t, []string{"help/billing", "help", "/"}, p.Set["wiki_ancestors"])
	require.Equal(t, []string{"help/pay", "help/shipping"}, p.Set["wiki_links"])
	require.Empty(t, p.Unset)
	require.NoError(t, wiki.Schema().Validate())
	_, err = wiki.Schema().Normalize(p.Set, true)
	require.NoError(t, err)

	p, err = wiki.PageMetadata("help", &extractor.Document{})
	require.NoError(t, err)
	require.Equal(t, "/", p.Set["wiki_parent"])
	require.Equal(t, []string{"wiki_links"}, p.Unset)
	for _, slug := range []string{"", ".", "../outside", "/root", "a//b", "a#section", "a|label"} {
		_, err := wiki.PageMetadata(slug, doc)
		require.Error(t, err, slug)
	}
	_, err = wiki.PageMetadata("help", nil)
	require.Error(t, err)
}
