package chunking

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
	"github.com/stretchr/testify/require"
)

func segment(id string, kind extractor.BlockType, text string, start, end int64) extractor.Block {
	return extractor.Block{ID: id, Type: kind, Text: text, Locations: []location.Span{{StartMS: &start, EndMS: &end}}}
}

func timeBounds(t *testing.T, spec store.ChunkSpec) (int64, int64) {
	t.Helper()
	var start, end int64
	found := false
	for _, span := range spec.Locations {
		if span.StartMS == nil || span.EndMS == nil || *span.StartMS >= *span.EndMS {
			t.Fatalf("invalid time span: %+v", span)
		}
		if !found {
			start, end = *span.StartMS, *span.EndMS
			found = true
			continue
		}
		if *span.StartMS < start {
			start = *span.StartMS
		}
		if *span.EndMS > end {
			end = *span.EndMS
		}
	}
	if !found {
		t.Fatalf("missing time spans: %+v", spec.Locations)
	}
	return start, end
}

func TestAudioWindows(t *testing.T) {
	first := segment("a", extractor.BlockText, "你好", 0, 1000)
	first.Speaker = "S1"
	second := segment("b", extractor.BlockTranscript, "世界", 800, 3000)
	second.Speaker = "S2"
	event := segment("d", extractor.BlockAudioEvent, "", 4000, 4500)
	event.Label = "掌声"
	d := &extractor.Document{Blocks: []extractor.Block{
		second, first, segment("c", extractor.BlockTranscript, "第三句", 3000, 4000), event,
		segment("e", extractor.BlockTranscript, "末句", 6000, 6100), segment("f", extractor.BlockTranscript, "结束", 40000, 40100),
	}}
	before, _ := json.Marshal(d)
	for _, strategy := range []Strategy{Audio{Duration: 3 * time.Second}, Audio{Size: 5}, Auto{Size: 5}, ParentChild{Parent: Audio{Size: 5}, Child: NewFixedSizeChunking(WithChunkSize(1))}} {
		got, err := Chunk(context.Background(), d, strategy)
		require.NoError(t, err)
		require.Len(t, got, 5)
		require.Equal(t, "你好\n世界", got[0].Content)
		start, end := timeBounds(t, got[0])
		require.EqualValues(t, 0, start)
		require.EqualValues(t, 3000, end)
		require.Equal(t, []string{"S1", "S2"}, got[0].Metadata["speaker_ids"])
		require.Equal(t, []string{"a", "b"}, got[0].Metadata["source_segment_ids"])
		require.Equal(t, "掌声", got[2].Content)
		require.Equal(t, "audio_event", got[2].Type)
		require.Equal(t, []string{"掌声"}, got[2].Metadata["event_labels"])
		require.Equal(t, "结束", got[4].Content)
	}
	after, _ := json.Marshal(d)
	require.Equal(t, before, after)
}

func TestVideoSceneFusion(t *testing.T) {
	d := &extractor.Document{Blocks: []extractor.Block{
		segment("b", extractor.BlockVideoScene, "", 5000, 10000),
		segment("frame", extractor.BlockKeyframe, "白板", 1500, 1501),
		segment("a", extractor.BlockVideoScene, "会议室", 1000, 5000),
		segment("both", extractor.BlockTranscript, "预算", 4200, 6000),
		segment("sound", extractor.BlockAudioEvent, "鼓掌", 5000, 5200),
		segment("before", extractor.BlockTranscript, "片头", 0, 1000),
		segment("after", extractor.BlockTranscript, "片尾", 10000, 12000),
	}}
	for _, strategy := range []Strategy{Video{}, Auto{}, ParentChild{Parent: Video{}, Child: NewFixedSizeChunking(WithChunkSize(1))}} {
		got, err := Chunk(context.Background(), d, strategy)
		require.NoError(t, err)
		require.Len(t, got, 4)
		require.Equal(t, "片头", got[0].Content)
		require.Equal(t, "会议室\n白板\n预算", got[1].Content)
		require.Equal(t, "a", got[1].Metadata["scene_id"])
		require.Equal(t, []string{"frame"}, got[1].Metadata["frame_ids"])
		require.Equal(t, []int64{1500}, got[1].Metadata["frame_timestamps_ms"])
		require.Equal(t, []string{"a", "frame", "both"}, got[1].Metadata["source_segment_ids"])
		require.Equal(t, "预算\n鼓掌", got[2].Content)
		start, end := timeBounds(t, got[2])
		require.EqualValues(t, 4200, start)
		require.EqualValues(t, 10000, end)
		require.Len(t, got[2].Locations, 3)
		require.Equal(t, "b", got[2].Locations[0].BlockID)
		require.Equal(t, "both", got[2].Locations[1].BlockID)
		require.Equal(t, "sound", got[2].Locations[2].BlockID)
		require.Equal(t, "片尾", got[3].Content)
	}
}

func TestVideoWithoutSceneAndMixedAuto(t *testing.T) {
	frames := []extractor.Block{
		segment("t", extractor.BlockTranscript, "讲解", 0, 1500),
		segment("f", extractor.BlockKeyframe, "图示", 1000, 1001),
		segment("g", extractor.BlockKeyframe, "结尾", 31000, 31001),
	}
	got, err := Chunk(context.Background(), &extractor.Document{Blocks: frames}, Video{})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "讲解\n图示", got[0].Content)
	_, end := timeBounds(t, got[0])
	require.EqualValues(t, 1500, end)
	doc := &extractor.Document{Blocks: append([]extractor.Block{{Type: extractor.BlockHeading, Text: "课程"}}, frames...)}
	doc.Blocks = append(doc.Blocks, extractor.Block{Type: extractor.BlockText, Text: "补充"}, frames[0])
	got, err = Chunk(context.Background(), doc, Auto{})
	require.NoError(t, err)
	require.Len(t, got, 4)
	require.Equal(t, "课程", got[0].Metadata[source.MetaMarkdownHeaderPath])
	require.Equal(t, "video_scene", got[0].Type)
	require.Equal(t, "补充", got[2].Content)
	require.Equal(t, "transcript", got[3].Type)
}

func TestMediaValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, strategy := range []Strategy{Audio{}, Video{}, Auto{}, Table{}} {
		_, err := strategy.Chunk(ctx, nil)
		require.ErrorIs(t, err, ErrNilDocument)
		for _, block := range []extractor.Block{
			{Type: extractor.BlockTranscript, Text: "missing time"},
			{Type: extractor.BlockText, Text: "partial", Locations: []location.Span{{StartMS: new(int64)}}},
			segment("bad", extractor.BlockTranscript, "negative", -1, 1),
			segment("bad", extractor.BlockTranscript, "empty", 1, 1),
		} {
			_, err := Chunk(ctx, &extractor.Document{Blocks: []extractor.Block{block}}, strategy)
			require.Error(t, err)
		}
	}
	doc := &extractor.Document{Blocks: []extractor.Block{segment("s", extractor.BlockVideoScene, "片头", 0, 1)}}
	for _, s := range []Strategy{Audio{}, Audio{Size: -1}, Video{Duration: time.Microsecond}, Table{Size: -1}} {
		_, err := s.Chunk(ctx, doc)
		require.Error(t, err)
	}
	cancel()
	for _, s := range []Strategy{Table{}, Audio{}, Video{}} {
		_, err := s.Chunk(ctx, doc)
		require.ErrorIs(t, err, context.Canceled)
	}
}
