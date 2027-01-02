package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
)

// AudioSegment is the seekable WAV supplied to RecognizeAudio. StartMS is
// relative to the original file. DurationMS rounds up to the next millisecond.
// The reader is valid only during the callback.
type AudioSegment struct {
	*bytes.Reader
	StartMS, DurationMS int64
}

func (p Parser) recognize(ctx context.Context, at time.Duration, pcm []int16) ([]extractor.Block, error) {
	data, err := wav(pcm)
	if err != nil {
		return nil, err
	}
	limit := int64((len(pcm) + 15) / 16)
	blocks, err := p.RecognizeAudio(ctx, &AudioSegment{Reader: bytes.NewReader(data), StartMS: at.Milliseconds(), DurationMS: limit})
	if err != nil {
		return nil, err
	}
	out := make([]extractor.Block, 0, len(blocks))
	for i, b := range blocks {
		if b.Type == extractor.BlockAudioEvent && strings.TrimSpace(b.Text) == "" {
			b.Text = b.Label
		}
		if (b.Type != extractor.BlockTranscript && b.Type != extractor.BlockAudioEvent) || strings.TrimSpace(b.Text) == "" {
			return nil, fmt.Errorf("invalid audio block %d", i)
		}
		found := false
		for j := range b.Locations {
			loc := &b.Locations[j]
			if loc.StartMS == nil && loc.EndMS == nil {
				continue
			}
			if loc.StartMS == nil || loc.EndMS == nil || *loc.StartMS < 0 || *loc.StartMS >= *loc.EndMS || *loc.EndMS > limit {
				return nil, fmt.Errorf("invalid time range for audio block %d", i)
			}
			start, end := at.Milliseconds()+*loc.StartMS, at.Milliseconds()+*loc.EndMS
			loc.StartMS, loc.EndMS = &start, &end
			found = true
		}
		if !found {
			return nil, fmt.Errorf("invalid time range for audio block %d", i)
		}
		out = append(out, b)
	}
	return out, ctx.Err()
}

func wav(pcm []int16) ([]byte, error) {
	samples := len(pcm)
	if samples < 1 || samples > 5*60*16000 {
		return nil, errors.New("invalid audio segment length")
	}
	size := uint32(samples) * 2
	data := make([]byte, 44+size)
	le := binary.LittleEndian
	copy(data, "RIFF")
	le.PutUint32(data[4:], size+36)
	copy(data[8:], "WAVEfmt ")
	le.PutUint32(data[16:], 16)
	le.PutUint16(data[20:], 1)
	le.PutUint16(data[22:], 1)
	le.PutUint32(data[24:], 16000)
	le.PutUint32(data[28:], 32000)
	le.PutUint16(data[32:], 2)
	le.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	le.PutUint32(data[40:], size)
	_, err := binary.Encode(data[44:], le, pcm)
	return data, err
}
