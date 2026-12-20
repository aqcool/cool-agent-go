//
// Tencent is pleased to support the open source community by making trpc-agent-go available.
//
// Copyright (C) 2026 Tencent.  All rights reserved.
//
// trpc-agent-go is licensed under the Apache License Version 2.0.
//
//

// Package main exposes a basic LLM agent over ACP stdio.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"go.uber.org/zap"

	"github.com/aqcool/cool-agent-go/agent/llmagent"
	"github.com/aqcool/cool-agent-go/log"
	"github.com/aqcool/cool-agent-go/model/openai"
	"github.com/aqcool/cool-agent-go/runner"
	acpserver "github.com/aqcool/cool-agent-go/server/acp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if err := configureLogging(); err != nil {
		return err
	}
	modelName := flag.String("model", "gpt-4o-mini", "OpenAI model name")
	flag.Parse()

	agent := llmagent.New(
		"acp-assistant",
		llmagent.WithModel(openai.New(*modelName)),
		llmagent.WithDescription("A helpful assistant exposed through ACP"),
		llmagent.WithInstruction("Answer the user's request clearly and concisely."),
	)
	r := runner.NewRunner("acp-example", agent)
	defer r.Close()

	server, err := acpserver.New(
		r,
		acpserver.WithImplementation("cool-agent-go-example", "1.0.0"),
	)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil &&
		!errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// configureLogging sends framework logs to standard error. Serve writes the
// ACP JSON-RPC stream to standard output, and the default loggers write there.
func configureLogging() error {
	config := zap.NewProductionConfig()
	logger, err := config.Build()
	if err != nil {
		return fmt.Errorf("configure logging: %w", err)
	}
	sugar := logger.Sugar()
	log.Default = sugar
	log.ContextDefault = sugar
	return nil
}
