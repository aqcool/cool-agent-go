package a2a

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEncodeDecodeStateDeltaMetadata_PublicWrapper(t *testing.T) {
	original := map[string][]byte{
		"foo": []byte(`{"k":"v"}`),
		"bar": nil,
	}

	encoded := EncodeStateDeltaMetadata(original)
	decoded := DecodeStateDeltaMetadata(encoded)

	require.Equal(t, original, decoded)
}
