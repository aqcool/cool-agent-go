package openai

import (
	"context"
	"strings"

	imodelrequest "github.com/aqcool/cool-agent-go/internal/modelrequest"
	"github.com/aqcool/cool-agent-go/model"
)

// Recovery is bound to persisted history at the tailoring input. SDK options
// and later request callbacks affect only outbound requests; recovery does
// not inspect their bodies or try to reconstruct their transformations.
func (m *Model) preTailoringRejection(ctx context.Context, req *model.Request, changed bool) string {
	if !imodelrequest.HasPreTailoringSummary(ctx) {
		return preTailoringNotRequested
	}
	if overridesChatMessages(m.extraFields) || overridesChatMessages(req.ExtraFields) {
		return imodelrequest.PreTailoringMessagesOverridden
	}
	if changed || !imodelrequest.MatchesPreTailoringSummary(ctx, req) {
		return imodelrequest.PreTailoringMessagesMismatch
	}
	return ""
}

// This private sentinel never enters diagnostics.
const preTailoringNotRequested = "not_requested"

func overridesChatMessages(extra map[string]any) bool {
	for path := range extra {
		path = strings.TrimPrefix(path, ":")
		if path == "messages" || strings.HasPrefix(path, "messages.") {
			return true
		}
	}
	return false
}
