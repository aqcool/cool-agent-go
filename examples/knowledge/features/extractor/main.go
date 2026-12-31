// 演示单独调用 OCR 和使用统一布局解析接口。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/extractor"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/docbolt"
	"github.com/aqcool/cool-agent-go/knowledge/extractor/mineru"
)

func main() {
	engine := flag.String("engine", "docbolt", "docbolt, ocr, mineru, mineru-file")
	endpoint := flag.String("endpoint", "http://localhost:8000", "HTTP service root")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("provide one local file")
	}
	if err := run(*engine, *endpoint, flag.Arg(0)); err != nil {
		log.Fatal(err)
	}
}

func run(engine, endpoint, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	var parser extractor.Parser
	switch engine {
	case "ocr":
		c := docbolt.New(docbolt.WithEndpoint(endpoint))
		page, err := c.Recognize(ctx, f, docbolt.Options{Words: true})
		if err != nil {
			return err
		}
		return out.Encode(page)
	case "docbolt":
		parser = docbolt.New(docbolt.WithEndpoint(endpoint))
	case "mineru", "mineru-file":
		opts := []mineru.Option{mineru.WithEndpoint(endpoint), mineru.WithAPIKey(os.Getenv("MINERU_API_KEY"))}
		if engine == "mineru-file" {
			opts = append(opts, mineru.WithFileParse())
		}
		parser = mineru.New(opts...)
	default:
		return fmt.Errorf("unknown engine %q", engine)
	}
	doc, err := parser.Parse(ctx, extractor.Input{Filename: filepath.Base(path), Reader: f})
	if err != nil {
		return err
	}
	return out.Encode(doc)
}
