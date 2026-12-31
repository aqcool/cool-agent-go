package code_test

import (
	"archive/tar"
	"bytes"
	"context"
	"testing"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/code"
	"github.com/stretchr/testify/require"
)

func TestSnapshotRejectsUnsafeEntries(t *testing.T) {
	for _, h := range []tar.Header{{Name: "../escape", Typeflag: tar.TypeReg}, {Name: "alias", Typeflag: tar.TypeSymlink, Linkname: "/tmp"}} {
		var data bytes.Buffer
		w := tar.NewWriter(&data)
		h.PAXRecords = map[string]string{"repo.name": "demo"}
		require.NoError(t, w.WriteHeader(&h))
		require.NoError(t, w.Close())
		_, err := (code.Parser{}).Parse(context.Background(), extractor.Input{Reader: &data})
		require.ErrorContains(t, err, "invalid repository snapshot entry")
	}
}
