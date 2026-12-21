// Package main demonstrates exporting a GraphAgent static structure snapshot.
package main

import (
	"context"
	"log"

	"github.com/aqcool/cool-agent-go/agent/structure"
)

func main() {
	ctx := context.Background()
	ag, err := buildAgent()
	if err != nil {
		log.Fatalf("Build graph agent failed: %v", err)
	}
	snapshot, err := structure.Export(ctx, ag)
	if err != nil {
		log.Fatalf("Export structure failed: %v", err)
	}
	printSnapshot(snapshot)
}
