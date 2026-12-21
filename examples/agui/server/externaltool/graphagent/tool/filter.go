package tool

// IsExternalTool reports whether name is handled by the graph external interrupt node.
func IsExternalTool(name string) bool {
	switch name {
	case ExternalSearchName, ExternalApprovalName:
		return true
	default:
		return false
	}
}
