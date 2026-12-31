// Package main demonstrates knowledge management operations.
//
// See the example README for the database, queue and embedding configuration.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"

	util "github.com/aqcool/cool-agent-go/examples/knowledge"
	"github.com/aqcool/cool-agent-go/examples/knowledge/ingest"
	"github.com/aqcool/cool-agent-go/knowledge"
	openaiembedder "github.com/aqcool/cool-agent-go/knowledge/embedder/openai"
	"github.com/aqcool/cool-agent-go/knowledge/source/file"
	"github.com/aqcool/cool-agent-go/knowledge/store"
)

var (
	vectorStore = flag.String("vectorstore", "pgvector", "Vector store type: inmemory|sqlitevec|pgvector|tcvector|elasticsearch")
)

func main() {
	flag.Parse()
	ctx := context.Background()
	vs, err := util.NewVectorStoreByType(util.VectorStoreType(*vectorStore))
	if err != nil {
		log.Fatal(err)
	}
	cfg := ingest.Config{Inputs: []ingest.Input{
		{Key: "file", Value: file.Input{URI: util.ExampleDataPath("file/llm.md"), Metadata: store.Metadata{"topic": "llm"}}},
		{Key: "file", Value: file.Input{URI: util.ExampleDataPath("file/golang.md"), Metadata: store.Metadata{"topic": "programming"}}},
	}, Inspect: func(ctx context.Context, db store.Store, scope store.Scope) error {
		items, err := db.ListItems(ctx, scope, store.ItemQuery{})
		if err != nil {
			return err
		}
		for _, item := range items.Rows {
			chunks, err := db.ListChunks(ctx, scope, item.ID, store.Page{WithTotal: true})
			if err != nil {
				return err
			}
			fmt.Printf("%d %s %s chunks=%v\n", item.ID, item.Title, item.ProcessStatus, chunks.Total)
			if item.Metadata["topic"] == "llm" {
				updated, err := db.PatchMetadata(ctx, scope, item.ID, store.MetadataPatch{Set: store.Metadata{"category": "documentation"}})
				if err != nil {
					return err
				}
				fmt.Println("Updated item", updated.ID, updated.Metadata)
			}
		}
		return nil
	}}
	_, err = ingest.Run(ctx, cfg, knowledge.WithVectorStore(vs), knowledge.WithEmbedder(openaiembedder.New()))
	if err != nil {
		log.Fatal(err)
	}
}
