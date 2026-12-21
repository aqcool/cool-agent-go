package workspaceio

import "context"

type workspaceCtxKey struct{}

// WithWorkspace binds w to ctx so callbacks down the chain can resolve
// it via WorkspaceFromContext. Returns ctx unchanged when w is nil so
// callers don't accidentally mask "no executor configured" with a
// non-nil sentinel.
func WithWorkspace(ctx context.Context, w *Workspace) context.Context {
	if ctx == nil || w == nil {
		return ctx
	}
	return context.WithValue(ctx, workspaceCtxKey{}, w)
}

// WorkspaceFromContext returns the Workspace previously bound via
// WithWorkspace. The boolean return is false when no Workspace was
// installed for the current invocation, allowing callers to gracefully
// fall back when the agent has no code executor configured.
func WorkspaceFromContext(ctx context.Context) (*Workspace, bool) {
	if ctx == nil {
		return nil, false
	}
	w, ok := ctx.Value(workspaceCtxKey{}).(*Workspace)
	if !ok || w == nil {
		return nil, false
	}
	return w, true
}
