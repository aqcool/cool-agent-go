package gateway

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aqcool/cool-agent-go/openclaw/internal/uploads"
)

func TestUploadContextName_HidesInboundPlaceholderNames(
	t *testing.T,
) {
	t.Parallel()

	require.Equal(
		t,
		"your audio message",
		uploadContextName(uploads.ListedFile{
			Name:     "file_11.oga",
			MimeType: "audio/ogg",
			Source:   uploads.SourceInbound,
		}),
	)
	require.Equal(
		t,
		"your video",
		uploadContextName(uploads.ListedFile{
			Name:     "file_10.mp4",
			MimeType: "video/mp4",
			Source:   uploads.SourceInbound,
		}),
	)
	require.Equal(
		t,
		"document.pdf",
		uploadContextName(uploads.ListedFile{
			Name:     "document.pdf",
			MimeType: "application/pdf",
			Source:   uploads.SourceInbound,
		}),
	)
}

func TestBuildUploadContextText_HidesPlaceholderNames(
	t *testing.T,
) {
	t.Parallel()

	text := buildUploadContextText([]uploads.ListedFile{{
		Name:     "file_11.oga",
		MimeType: "audio/ogg",
		Source:   uploads.SourceInbound,
	}})
	require.Contains(t, text, "your audio message")
	require.NotContains(t, text, "file_11.oga")
}
