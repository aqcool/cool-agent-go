// Package main shows how to build a custom OpenClaw distribution by
// importing `openclaw/app` and enabling plugins via anonymous imports.
package main

import (
	"os"

	"github.com/aqcool/cool-agent-go/openclaw/app"

	_ "github.com/aqcool/cool-agent-go/openclaw/plugins/echotool"
	_ "github.com/aqcool/cool-agent-go/openclaw/plugins/stdin"
)

func main() {
	os.Exit(app.Main(os.Args[1:]))
}
