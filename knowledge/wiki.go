package knowledge

import (
	"context"
	"slices"
	"strconv"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/aqcool/cool-agent-go/knowledge/wiki"
)

func (k *BuiltinKnowledge) updateWikiPage(ctx context.Context, base *store.Knowledge, item *store.Item, layout *extractor.Document) error {
	// Existing Wiki bases without the page schema retain ordinary document ingestion.
	if (base.Type != store.KnowledgeTypeWiki && base.Processing["wiki"] != true) || item.Metadata["faq_generated"] == true || !slices.ContainsFunc(base.MetadataSchema, func(f store.FieldDefinition) bool {
		return f.Key == "wiki_slug"
	}) {
		return nil
	}
	slug := strconv.FormatInt(item.ID, 10)
	if raw, ok := item.Metadata["wiki_slug"]; ok {
		slug, _ = raw.(string)
	}
	patch, err := wiki.PageMetadata(slug, layout)
	if err != nil {
		return err
	}
	return k.patchItem(ctx, item, patch)
}
