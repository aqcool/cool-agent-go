package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

func blockTime(t *testing.T, b extractor.Block) (int64, int64) {
	t.Helper()
	for _, span := range b.Locations {
		if span.StartMS != nil && span.EndMS != nil {
			return *span.StartMS, *span.EndMS
		}
	}
	t.Fatalf("missing time location: %+v", b)
	return 0, 0
}

func chunkTime(t *testing.T, spec store.ChunkSpec) (int64, int64) {
	t.Helper()
	var start, end int64
	found := false
	for _, span := range spec.Locations {
		if span.StartMS == nil || span.EndMS == nil {
			continue
		}
		if !found || *span.StartMS < start {
			start = *span.StartMS
		}
		if !found || *span.EndMS > end {
			end = *span.EndMS
		}
		found = true
	}
	if !found {
		t.Fatalf("missing time locations: %+v", spec.Locations)
	}
	return start, end
}

func input(t *testing.T, name string) extractor.Input {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return extractor.Input{Reader: bytes.NewReader(data), Size: int64(len(data)), Filename: name}
}

func TestAudioSegment(t *testing.T) {
	start, end := int64(0), int64(1)
	p := Parser{RecognizeAudio: func(_ context.Context, r io.Reader) ([]extractor.Block, error) {
		segment, ok := r.(*AudioSegment)
		if !ok || segment.StartMS != 300125 || segment.DurationMS != 1 {
			t.Fatalf("unexpected segment: %+v", r)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		le := binary.LittleEndian
		if len(data) != 76 || string(data[:4]) != "RIFF" || string(data[8:16]) != "WAVEfmt " ||
			le.Uint32(data[4:]) != 68 || le.Uint16(data[20:]) != 1 || le.Uint16(data[22:]) != 1 ||
			le.Uint32(data[24:]) != 16000 || le.Uint16(data[34:]) != 16 || string(data[36:40]) != "data" ||
			le.Uint32(data[40:]) != 32 || int16(le.Uint16(data[44:])) != -1234 {
			t.Fatalf("invalid WAV: %x", data)
		}
		return []extractor.Block{{Type: extractor.BlockTranscript, Text: "hello", Locations: []location.Span{{StartMS: &start, EndMS: &end}}}}, nil
	}}
	pcm := make([]int16, 16)
	pcm[0] = -1234
	blocks, err := p.recognize(t.Context(), 5*time.Minute+125*time.Millisecond, pcm)
	startMS, endMS := blockTime(t, blocks[0])
	if err != nil || len(blocks) != 1 || startMS != 300125 || endMS != 300126 || start != 0 || end != 1 {
		t.Fatalf("segment offset: %+v, %v", blocks, err)
	}
	end = 2
	if _, err = p.recognize(t.Context(), 5*time.Minute+125*time.Millisecond, pcm); err == nil {
		t.Fatal("accepted a timestamp beyond the segment")
	}
}

func TestMediaAuto(t *testing.T) {
	p := Parser{
		RecognizeAudio: func(_ context.Context, r io.Reader) ([]extractor.Block, error) {
			n, err := io.Copy(io.Discard, r)
			if err != nil || n != 44+2*32000 {
				t.Fatalf("WAV bytes %d, err %v", n, err)
			}
			start, end := int64(0), int64(2000)
			return []extractor.Block{{Type: extractor.BlockTranscript, Text: "speech", Speaker: "alice", Locations: []location.Span{{StartMS: &start, EndMS: &end}}}}, nil
		},
		DescribeFrame: func(_ context.Context, r io.Reader) (string, error) {
			_, err := jpeg.Decode(r)
			return "picture", err
		},
	}
	ctx := t.Context()
	in := input(t, "sample.mp4")
	in.SaveAsset = func(_ context.Context, name string, r io.Reader) (string, error) {
		_, err := jpeg.Decode(r)
		return "asset/" + name, err
	}
	doc, err := p.Parse(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 2 {
		t.Fatal(doc.Blocks)
	}
	a, b := doc.Blocks[0], doc.Blocks[1]
	aStart, aEnd := blockTime(t, a)
	bStart, bEnd := blockTime(t, b)
	if a.ID == "" || a.ID == b.ID || aStart != 0 || aEnd != 2000 || b.Type != extractor.BlockKeyframe ||
		b.URI != "asset/frames/1000.jpg" || bStart != 1000 || bEnd != 1001 || a.Speaker != "alice" {
		t.Fatalf("unexpected layout: %+v", doc)
	}
	if doc.Media == nil || doc.Media.DurationMS <= 0 || doc.Media.Width <= 0 || doc.Media.Height <= 0 || doc.Media.VideoCodec == "" {
		t.Fatalf("unexpected media metadata: %+v", doc.Media)
	}
	chunks, err := chunking.Chunk(ctx, doc, chunking.Auto{})
	if err != nil || len(chunks) != 1 || chunks[0].Content != "speech\npicture" {
		t.Fatalf("chunks: %+v, err %v", chunks, err)
	}
	start, end := chunkTime(t, chunks[0])
	speakers, _ := chunks[0].Metadata["speaker_ids"].([]string)
	if start != 0 || end != 2000 || len(chunks[0].Locations) != 2 || chunks[0].Locations[0].BlockID != a.ID || chunks[0].Locations[1].BlockID != b.ID ||
		len(speakers) != 1 || speakers[0] != "alice" {
		t.Fatalf("chunks: %+v, err %v", chunks, err)
	}
}

func TestCMAFScenes(t *testing.T) {
	p := Parser{DetectScenes: true, DescribeFrame: func(_ context.Context, r io.Reader) (string, error) {
		img, err := jpeg.Decode(r)
		if err != nil {
			return "", err
		}
		red, green, _, _ := img.At(10, 10).RGBA()
		switch {
		case green > 32768:
			return "white", nil
		case red > 32768:
			return "red", nil
		default:
			return "black", nil
		}
	}}
	ctx := t.Context()
	doc, err := p.Parse(ctx, input(t, "cmafcuts.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := chunking.Chunk(ctx, doc, chunking.Auto{})
	if err != nil || len(chunks) != 3 || len(doc.Blocks) != 6 {
		t.Fatalf("scenes: %+v, err %v", chunks, err)
	}
	for i, want := range []string{"black", "white", "red"} {
		start := int64(125 + i*1000)
		c := chunks[i]
		gotStart, gotEnd := chunkTime(t, c)
		frameStart, _ := blockTime(t, doc.Blocks[2*i+1])
		if c.Content != want || gotStart != start || gotEnd != start+1000 || frameStart != start+500 {
			t.Errorf("scene %d: %+v", i, c)
		}
	}
}

func TestAudioOnly(t *testing.T) {
	start, end := int64(0), int64(1000)
	p := Parser{RecognizeAudio: func(context.Context, io.Reader) ([]extractor.Block, error) {
		return []extractor.Block{{Type: extractor.BlockAudioEvent, Label: "bell", Locations: []location.Span{{StartMS: &start, EndMS: &end}}}}, nil
	}}
	formats := p.SupportedFormats()
	formats[0] = ".bad"
	if !extractor.Supports(p, ".mp4") || !extractor.Supports(p, ".m4a") || !extractor.Supports(p, ".wav") || !extractor.Supports(p, ".avi") || slices.Contains(p.SupportedFormats(), ".bad") {
		t.Fatal(p.SupportedFormats())
	}
	doc, err := p.Parse(t.Context(), input(t, "mono.m4a"))
	if err != nil || len(doc.Blocks) != 1 || doc.Blocks[0].Text != "bell" {
		t.Fatal(doc, err)
	}
}

func TestLimitsAndCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	p := Parser{DescribeFrame: func(context.Context, io.Reader) (string, error) { return "frame", nil }}
	if extractor.Supports(p, ".m4a") {
		t.Fatal("frame-only parser advertised M4A")
	}
	for _, name := range []string{"zero-parser", "wrong-track", "unknown-size", "short", "duration", "invalid", "cancel", "model", "save", "silence", "ok"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			in := input(t, "sample.mp4")
			parser := p
			var want error
			switch name {
			case "zero-parser":
				parser = Parser{}
			case "wrong-track":
				in = input(t, "mono.m4a")
			case "unknown-size":
				in.Size = 0
				parser.MaxBytes = 20
			case "short":
				in.Size++
			case "duration":
				parser.MaxDuration = time.Second
			case "invalid":
				in.Reader = bytes.NewReader([]byte("bad input"))
				in.Size = 0
			case "cancel":
				want = context.Canceled
				parser.DescribeFrame = func(context.Context, io.Reader) (string, error) { cancel(); return "frame", nil }
			case "model":
				want = errors.New("model failed")
				parser.DescribeFrame = func(context.Context, io.Reader) (string, error) { return "", want }
			case "save":
				want = errors.New("asset failed")
				in.SaveAsset = func(context.Context, string, io.Reader) (string, error) { return "", want }
			case "silence":
				parser = Parser{RecognizeAudio: func(context.Context, io.Reader) ([]extractor.Block, error) { return nil, nil }}
			case "ok":
				parser.MaxBytes = in.Size
			}
			doc, err := parser.Parse(ctx, in)
			if name == "ok" {
				if err != nil || doc == nil {
					t.Fatal(err)
				}
			} else if doc != nil || err == nil || want != nil && !errors.Is(err, want) {
				t.Fatalf("doc=%v err=%v", doc, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatal(entries, err)
			}
		})
	}
}
