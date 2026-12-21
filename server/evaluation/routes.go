package evaluation

import "net/http"

// RouteRegistrar registers extra routes onto the evaluation server mux.
type RouteRegistrar interface {
	RegisterRoutes(mux *http.ServeMux, server *Server) error
}
