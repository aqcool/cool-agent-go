package chunking

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

// Audio groups timed speech and audio events in chronological order.
// A single segment is never split, even when it exceeds either target.
type Audio struct {
	// Size is the target rune count including separators. Zero uses 800.
	Size int
	// Duration limits the span of a group. Zero uses 30 seconds.
	Duration time.Duration
}

// Video combines each explicit scene with overlapping transcripts, sound
// events and keyframes. Size and Duration use Audio's defaults and apply
// to segments outside explicit scenes. Each scene stays whole.
type Video Audio

// Chunk groups adjacent segments of the same kind. Each block must have a
// valid time interval. Timed text is treated as speech. Speaker and Label
// identify speakers and audio events.
func (a Audio) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	if doc == nil {
		return nil, ErrNilDocument
	}
	return mediaChunks(ctx, doc.Blocks, a, false)
}

// Chunk keeps source IDs and timestamps for playback. Video without explicit
// scenes uses time windows, combining different kinds of timed evidence.
// Each keyframe must have a nonempty interval, e.g. [t, t+1) milliseconds.
func (v Video) Chunk(ctx context.Context, doc *extractor.Document) ([]store.ChunkSpec, error) {
	if doc == nil {
		return nil, ErrNilDocument
	}
	return mediaChunks(ctx, doc.Blocks, Audio(v), true)
}

func timed(b extractor.Block) bool {
	return locationsTimed(b.Locations) || b.Type == extractor.BlockTranscript || b.Type == extractor.BlockAudioEvent || visual(b)
}

func visual(b extractor.Block) bool {
	return b.Type == extractor.BlockVideoScene || b.Type == extractor.BlockKeyframe
}

func mediaRun(blocks []extractor.Block) (int, bool) {
	video := false
	for i, b := range blocks {
		if !timed(b) {
			return i, video
		}
		video = video || visual(b)
	}
	return len(blocks), video
}

func mediaChunks(ctx context.Context, blocks []extractor.Block, a Audio, video bool) ([]store.ChunkSpec, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a.Size < 0 {
		return nil, ErrInvalidChunkSize
	}
	if a.Size == 0 {
		a.Size = 800
	}
	if a.Duration == 0 {
		a.Duration = 30 * time.Second
	}
	if a.Duration < time.Millisecond {
		return nil, errors.New("media duration must be at least one millisecond")
	}
	ordered, err := orderedMedia(ctx, blocks, video)
	if err != nil {
		return nil, err
	}
	var out []store.ChunkSpec
	var covered []bool
	if video {
		out, covered, err = videoScenes(ctx, ordered)
		if err != nil {
			return nil, err
		}
	}
	for i := 0; i < len(ordered); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if video && covered[i] {
			i++
			continue
		}
		s, j := a.window(ordered, covered, i)
		if !isBlankText(s.Content) {
			out = append(out, s)
		}
		i = j
	}
	if len(out) == 0 {
		return nil, ErrEmptyDocument
	}
	if video {
		sort.SliceStable(out, func(i, j int) bool {
			a, _, _ := locationsTime(out[i].Locations)
			b, _, _ := locationsTime(out[j].Locations)
			return a < b
		})
	}
	for i := range out {
		setIndex(&out[i], i)
	}
	return out, nil
}

// Covered entries belong to explicit scenes and terminate a fallback window.
func (a Audio) window(ordered []extractor.Block, covered []bool, i int) (store.ChunkSpec, int) {
	video := covered != nil
	first := ordered[i]
	start, end, _ := blockTime(first)
	used := utf8.RuneCountInString(first.Text)
	j := i + 1
	for ; j < len(ordered); j++ {
		b := ordered[j]
		if (video && covered[j]) || (!video && b.Type != first.Type) {
			break
		}
		_, nextEnd, _ := blockTime(b)
		used += utf8.RuneCountInString(b.Text) + 1
		if nextEnd > end {
			if used > a.Size || nextEnd-start > a.Duration.Milliseconds() {
				break
			}
			end = nextEnd
		} else if used > a.Size || end-start > a.Duration.Milliseconds() {
			break
		}
	}
	kind := first.Type
	if video {
		kind = extractor.BlockVideoScene
	}
	return mediaSpec(kind, ordered[i:j]), j
}

func orderedMedia(ctx context.Context, blocks []extractor.Block, video bool) ([]extractor.Block, error) {
	ordered := slices.Clone(blocks)
	for i, b := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, _, err := blockTime(b); err != nil {
			return nil, err
		}
		if !video && visual(b) {
			return nil, fmt.Errorf("visual block %q in audio", b.ID)
		}
		if b.Type == "" || b.Type == extractor.BlockText {
			ordered[i].Type = extractor.BlockTranscript
		}
		if b.Type == extractor.BlockAudioEvent && isBlankText(b.Text) {
			ordered[i].Text = b.Label
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, _, _ := blockTime(ordered[i])
		b, _, _ := blockTime(ordered[j])
		return a < b
	})
	return ordered, nil
}

// A transcript spanning a cut belongs to both scenes. Keep evidence outside
// scenes for windowing, including clips before the first scene.
func videoScenes(ctx context.Context, ordered []extractor.Block) ([]store.ChunkSpec, []bool, error) {
	var out []store.ChunkSpec
	covered := make([]bool, len(ordered))
	left := 0
	for i, scene := range ordered {
		if scene.Type != extractor.BlockVideoScene {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		start, end, _ := blockTime(scene)
		for left < i {
			_, endMS, _ := blockTime(ordered[left])
			if endMS > start {
				break
			}
			left++
		}
		group := []extractor.Block{scene}
		covered[i] = true
		for j := left; j < len(ordered); j++ {
			bStart, bEnd, _ := blockTime(ordered[j])
			if bStart >= end {
				break
			}
			if ordered[j].Type != extractor.BlockVideoScene && bEnd > start {
				group = append(group, ordered[j])
				covered[j] = true
			}
		}
		s := mediaSpec(scene.Type, group)
		if !isBlankText(s.Content) {
			out = append(out, s)
		}
	}
	return out, covered, nil
}

func mediaSpec(kind extractor.BlockType, group []extractor.Block) store.ChunkSpec {
	m := store.Metadata{}
	if len(group) == 1 || group[0].Type == extractor.BlockVideoScene {
		maps.Copy(m, group[0].Metadata)
	}
	delete(m, source.MetaEmbeddingText)
	if len(group) == 1 && group[0].EmbeddingText != "" {
		m[source.MetaEmbeddingText] = group[0].EmbeddingText
	}
	var lines, ids, speakers, events, frames, languages []string
	var times []int64
	var locations []location.Span
	for _, b := range group {
		for _, span := range b.Locations {
			span.BlockID = b.ID
			locations = append(locations, span)
		}
		if !isBlankText(b.Text) {
			lines = append(lines, b.Text)
		}
		if b.ID != "" {
			ids = append(ids, b.ID)
		}
		if b.Speaker != "" && !slices.Contains(speakers, b.Speaker) {
			speakers = append(speakers, b.Speaker)
		}
		if b.Language != "" && !slices.Contains(languages, b.Language) {
			languages = append(languages, b.Language)
		}
		switch b.Type {
		case extractor.BlockVideoScene:
			m["scene_id"] = b.ID
		case extractor.BlockKeyframe:
			frames = append(frames, b.ID)
			start, _, _ := blockTime(b)
			times = append(times, start)
		case extractor.BlockAudioEvent:
			if b.Label != "" && !slices.Contains(events, b.Label) {
				events = append(events, b.Label)
			}
		}
	}
	if len(ids) > 0 {
		m["source_segment_ids"] = ids
	}
	if len(speakers) > 0 {
		m["speaker_ids"] = speakers
	}
	if len(languages) > 0 {
		m["languages"] = languages
	}
	if len(events) > 0 {
		m["event_labels"] = events
	}
	if len(frames) > 0 {
		m["frame_ids"], m["frame_timestamps_ms"] = frames, times
	}
	return store.ChunkSpec{
		Type: string(kind), Content: strings.Join(lines, "\n"),
		Locations: locations, Metadata: m,
	}
}
