// Command media runs the same parser binding a knowledge worker can register.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/aqcool/cool-agent-go/knowledge"
	"github.com/aqcool/cool-agent-go/knowledge/chunking"
	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/media"
	"github.com/aqcool/cool-agent-go/knowledge/location"
	"github.com/aqcool/cool-agent-go/model"
	"github.com/aqcool/cool-agent-go/model/openai"
	sdk "github.com/openai/openai-go"
)

func main() {
	asr := flag.String("asr", "", "transcription model with timed segments")
	vision := flag.String("vision", "", "image-capable chat model")
	flag.Parse()
	if flag.NArg() != 1 || (*asr == "" && *vision == "") {
		log.Fatal("provide a local file and at least one of -asr or -vision")
	}
	var m model.Model
	if *vision != "" {
		m = openai.New(*vision, openai.WithBaseURL(os.Getenv("OPENAI_BASE_URL")))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, mediaBinding(*asr, m), flag.Arg(0), os.Stdout); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

// The host chooses the clients and translates their results at registration.
func mediaBinding(asr string, vision model.Model) knowledge.ParserBinding {
	var p media.Parser
	if asr != "" {
		client := sdk.NewClient()
		p.RecognizeAudio = func(ctx context.Context, wav io.Reader) ([]extractor.Block, error) {
			result, err := client.Audio.Transcriptions.New(ctx, sdk.AudioTranscriptionNewParams{
				Model:                  sdk.AudioModel(asr),
				File:                   sdk.File(wav, "clip.wav", "audio/wav"),
				ResponseFormat:         sdk.AudioResponseFormatVerboseJSON,
				TimestampGranularities: []string{"segment"},
			})
			if err != nil {
				return nil, err
			}
			if result == nil {
				return nil, errors.New("empty ASR response")
			}
			// This SDK version exposes the timed segments only in the raw response.
			return transcript(result.RawJSON())
		}
	}
	if vision != nil {
		p.DescribeFrame = func(ctx context.Context, jpeg io.Reader) (string, error) {
			data, err := io.ReadAll(jpeg)
			if err != nil {
				return "", err
			}
			msg := model.NewUserMessage("简要描述画面中可见的场景、动作和文字。不要推测声音或画面外的信息。")
			msg.AddImageData(data, "auto", "jpeg")
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			responses, err := vision.GenerateContent(ctx, model.NewRequest([]model.Message{msg}))
			if err != nil {
				return "", err
			}
			var text string
			for resp := range responses {
				if resp == nil {
					return "", errors.New("empty vision response")
				}
				if resp.Error != nil {
					return "", resp.Error
				}
				if len(resp.Choices) > 0 && resp.Choices[0].Message.Content != "" {
					text = resp.Choices[0].Message.Content
				}
			}
			return text, ctx.Err()
		}
	}
	return knowledge.ParserBinding{Key: "media", Parser: p, Chunker: chunking.Auto{}}
}

func transcript(raw string) ([]extractor.Block, error) {
	var result struct {
		Segments []struct {
			Start, End *float64
			Text       string
		}
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	if result.Segments == nil {
		return nil, errors.New("ASR response has no timed segments")
	}
	blocks := make([]extractor.Block, 0, len(result.Segments))
	for i, s := range result.Segments {
		if s.Start == nil || s.End == nil || *s.Start < 0 || *s.End <= *s.Start {
			return nil, fmt.Errorf("invalid ASR segment %d", i)
		}
		start, end := int64(math.Round(*s.Start*1000)), int64(math.Round(*s.End*1000))
		blocks = append(blocks, extractor.Block{
			Type: extractor.BlockTranscript, Text: strings.TrimSpace(s.Text),
			Locations: []location.Span{{StartMS: &start, EndMS: &end}},
		})
	}
	return blocks, nil
}

func run(ctx context.Context, b knowledge.ParserBinding, path string, out io.Writer) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	doc, err := b.Parser.Parse(ctx, extractor.Input{Filename: filepath.Base(path), Reader: file})
	if err != nil {
		return err
	}
	chunks, err := chunking.Chunk(ctx, doc, b.Chunker)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(chunks)
}
