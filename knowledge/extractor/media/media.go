// Package media parses local audio and video using cool-media-go and caller-provided models.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	native "github.com/aqcool/cool-media-go"
)

// Parser requires at least one model callback. Callbacks run serially per
// document, must support concurrent parses and must consume readers before returning.
type Parser struct {
	// RecognizeAudio receives an *AudioSegment with up to five minutes of mono 16 kHz PCM16 WAV.
	// Return transcript or audio event blocks with segment-relative millisecond
	// intervals. Silence may return no blocks. Speaker IDs must be document-wide.
	RecognizeAudio func(context.Context, io.Reader) ([]extractor.Block, error)
	// DescribeFrame receives a JPEG and returns its visual description.
	DescribeFrame func(context.Context, io.Reader) (string, error)
	// DetectScenes adds hard-cut boundaries and samples more densely between
	// cuts. Shots shorter than a second may have no sampled frame.
	DetectScenes bool
	// MaxBytes limits the original size. Zero means 4 GiB. Negative limits are invalid.
	MaxBytes int64
	// MaxDuration limits the file timeline. Zero means four hours. Negative limits are invalid.
	MaxDuration time.Duration
}

var _ extractor.Parser = Parser{}

// SupportedFormats lists candidate extensions. Actual support depends on the
// container, codecs and available tracks. Each call returns a fresh slice.
func (p Parser) SupportedFormats() []string {
	if p.RecognizeAudio == nil && p.DescribeFrame == nil {
		return nil
	}
	formats := []string{".mp4", ".mov", ".mkv", ".webm", ".m4v", ".avi"}
	if p.RecognizeAudio != nil {
		formats = append(formats, ".m4a", ".wav", ".mp3", ".flac", ".aac", ".ogg", ".opus")
	}
	return formats
}

// Parse spools the original to a private temporary file without closing the input.
// It returns timed evidence on the original timeline or an error without a partial
// document. The caller owns assets already saved if a later operation fails.
func (p Parser) Parse(ctx context.Context, in extractor.Input) (*extractor.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.RecognizeAudio == nil && p.DescribeFrame == nil {
		return nil, errors.New("media: missing model callbacks")
	}
	if p.MaxBytes == 0 {
		p.MaxBytes = 4 << 30
	}
	if p.MaxDuration == 0 {
		p.MaxDuration = 4 * time.Hour
	}
	if in.Reader == nil || p.MaxBytes < 0 || p.MaxDuration < 0 || in.Size < 0 || in.Size > p.MaxBytes {
		return nil, errors.New("media: invalid input or limits")
	}
	tmp, err := os.CreateTemp("", "knowledge-media-*")
	if err != nil {
		return nil, fmt.Errorf("media: create temporary file: %w", err)
	}
	defer os.Remove(tmp.Name())
	err = copyOriginal(ctx, tmp, in, p.MaxBytes)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return nil, fmt.Errorf("media: copy original: %w", err)
	}
	f, err := native.Open(tmp.Name())
	if err != nil {
		return nil, fmt.Errorf("media: open original: %w", err)
	}
	defer f.Close()
	return p.extract(ctx, f, in.SaveAsset)
}

func (p Parser) extract(ctx context.Context, f *native.File, save extractor.AssetSaver) (*extractor.Document, error) {
	info := f.Info()
	if info.Duration > p.MaxDuration {
		return nil, fmt.Errorf("media: duration %s exceeds %s", info.Duration, p.MaxDuration)
	}
	var blocks []extractor.Block
	if info.AudioCodec != "" && p.RecognizeAudio != nil {
		err := f.Audio(ctx, 5*time.Minute, func(at time.Duration, pcm []int16) error {
			segments, err := p.recognize(ctx, at, pcm)
			if err != nil {
				return fmt.Errorf("recognize at %s: %w", at, err)
			}
			blocks = append(blocks, segments...)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("media: audio: %w", err)
		}
	}
	if info.VideoCodec != "" && p.DescribeFrame != nil {
		video, err := p.video(ctx, f, save)
		if err != nil {
			return nil, fmt.Errorf("media: video: %w", err)
		}
		blocks = append(blocks, video...)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return nil, errors.New("media: no searchable audio or video")
	}
	sort.SliceStable(blocks, func(i, j int) bool {
		a, _, _ := timeRange(blocks[i])
		b, _, _ := timeRange(blocks[j])
		return a < b
	})
	for i := range blocks {
		blocks[i].ID = fmt.Sprintf("media-%d", i+1)
	}
	return &extractor.Document{
		Media: &extractor.Media{
			DurationMS: info.Duration.Milliseconds(),
			Width:      info.Width,
			Height:     info.Height,
			AudioCodec: info.AudioCodec,
			VideoCodec: info.VideoCodec,
			SampleRate: info.SampleRate,
			Channels:   info.Channels,
		},
		Blocks: blocks,
	}, nil
}

func copyOriginal(ctx context.Context, dst io.Writer, in extractor.Input, limit int64) error {
	if in.Size > 0 {
		limit = in.Size
	}
	var size int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Probe one extra byte at the limit, checking cancellation between batches.
		n, err := io.CopyN(dst, in.Reader, min(1<<20, limit-size)+1)
		size += n
		if size > limit {
			return errors.New("original exceeds size limit")
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if size == 0 || in.Size > 0 && size != in.Size {
		return errors.New("empty or incomplete original")
	}
	return ctx.Err()
}

func (p Parser) video(ctx context.Context, f *native.File, save extractor.AssetSaver) ([]extractor.Block, error) {
	var blocks []extractor.Block
	const window = 30 * time.Second
	interval := window
	if p.DetectScenes {
		err := f.Scenes(ctx, func(start, end time.Duration) error {
			a, b := start.Milliseconds(), end.Milliseconds()
			if a < b {
				interval = min(interval, max(time.Second, end-start))
				blocks = append(blocks, extractor.Block{Type: extractor.BlockVideoScene, Locations: []location.Span{{StartMS: &a, EndMS: &b}}})
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("detect scenes: %w", err)
		}
		if len(blocks) < 2 {
			blocks = nil
			interval = window
		}
	}
	scenes := blocks
	var nextMS int64
	err := f.Frames(ctx, native.FrameOptions{Interval: interval, Exact: true}, func(at time.Duration, jpeg []byte) error {
		start := at.Milliseconds()
		// Frames samples at a fixed cadence. Describe at most one frame per
		// scene window even if a short shot needed a finer sampling interval.
		for len(scenes) > 0 {
			_, end, _ := timeRange(scenes[0])
			if start < end {
				break
			}
			scenes = scenes[1:]
		}
		if len(scenes) > 0 {
			if start < nextMS {
				return nil
			}
			base, end, _ := timeRange(scenes[0])
			nextMS = min(end, base+((start-base)/window.Milliseconds()+1)*window.Milliseconds())
		}
		text, err := p.DescribeFrame(ctx, bytes.NewReader(jpeg))
		if err != nil {
			return fmt.Errorf("describe frame at %s: %w", at, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("empty frame description at %s", at)
		}
		end := start + 1
		b := extractor.Block{Type: extractor.BlockKeyframe, Text: text, Locations: []location.Span{{StartMS: &start, EndMS: &end}}}
		if save != nil {
			b.URI, err = save(ctx, fmt.Sprintf("frames/%d.jpg", start), bytes.NewReader(jpeg))
			if err != nil {
				return fmt.Errorf("save frame at %s: %w", at, err)
			}
			if strings.TrimSpace(b.URI) == "" {
				return errors.New("missing frame URI")
			}
		}
		blocks = append(blocks, b)
		return nil
	})
	return blocks, err
}

// timeRange returns the bounding millisecond interval from a block's timed locations.
func timeRange(b extractor.Block) (start, end int64, err error) {
	found := false
	for _, loc := range b.Locations {
		if loc.StartMS == nil && loc.EndMS == nil {
			continue
		}
		if loc.StartMS == nil || loc.EndMS == nil || *loc.StartMS < 0 || *loc.StartMS >= *loc.EndMS {
			return 0, 0, fmt.Errorf("invalid time range for block %q", b.ID)
		}
		if !found {
			start, end = *loc.StartMS, *loc.EndMS
			found = true
			continue
		}
		start, end = min(start, *loc.StartMS), max(end, *loc.EndMS)
	}
	if !found {
		return 0, 0, fmt.Errorf("missing time range for block %q", b.ID)
	}
	return start, end, nil
}
