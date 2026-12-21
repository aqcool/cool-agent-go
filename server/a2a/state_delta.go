package a2a

import ia2a "github.com/aqcool/cool-agent-go/internal/a2a"

// EncodeStateDeltaMetadata converts Event.StateDelta into A2A metadata.
func EncodeStateDeltaMetadata(stateDelta map[string][]byte) map[string]any {
	return ia2a.EncodeStateDeltaMetadata(stateDelta)
}

// DecodeStateDeltaMetadata restores Event.StateDelta from encoded A2A metadata.
func DecodeStateDeltaMetadata(raw any) map[string][]byte {
	return ia2a.DecodeStateDeltaMetadata(raw)
}
