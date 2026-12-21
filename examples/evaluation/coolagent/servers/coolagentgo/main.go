// Package main exposes the Go reference service for the Cool-Agent evaluation example.
package main

import (
	"flag"
	"log"
	"net/http"
	"net/url"

	"github.com/aqcool/cool-agent-go/model/openai"
	rootrunner "github.com/aqcool/cool-agent-go/runner"
	servercoolagent "github.com/aqcool/cool-agent-go/server/coolagent"
)

var (
	addr      = flag.String("addr", "127.0.0.1:8081", "Listen address for the Cool-Agent service")
	basePath  = flag.String("base-path", "/cool-agent/v1/apps", "Base path exposed by the Cool-Agent service")
	modelName = flag.String("model", "gpt-5.2", "Model identifier used by the travel agent")
	streaming = flag.Bool("streaming", false, "Stream model responses from the travel agent")
)

func main() {
	flag.Parse()
	travelAgent := newTravelAgent(openai.New(*modelName), *streaming)
	travelRunner := rootrunner.NewRunner(appName, travelAgent)
	defer travelRunner.Close()
	server, err := servercoolagent.New(
		servercoolagent.WithAppName(appName),
		servercoolagent.WithBasePath(*basePath),
		servercoolagent.WithAgent(travelAgent),
		servercoolagent.WithRunner(travelRunner),
	)
	if err != nil {
		log.Fatal(err)
	}
	if err := logServerRoutes(*addr, *basePath); err != nil {
		log.Fatal(err)
	}
	if err := http.ListenAndServe(*addr, server.Handler()); err != nil {
		log.Fatal(err)
	}
}

func logServerRoutes(addr string, basePath string) error {
	servicePath, err := url.JoinPath(basePath, appName)
	if err != nil {
		return err
	}
	structurePath, err := url.JoinPath(basePath, appName, "structure")
	if err != nil {
		return err
	}
	runsPath, err := url.JoinPath(basePath, appName, "runs")
	if err != nil {
		return err
	}
	log.Printf("Cool-Agent service listening on %s%s", addr, servicePath)
	log.Printf("Cool-Agent structure route: GET %s", structurePath)
	log.Printf("Cool-Agent runs route: POST %s", runsPath)
	return nil
}
