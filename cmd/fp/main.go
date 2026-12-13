package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"fireplace/internal/claude"
	"fireplace/internal/communication"
	"fireplace/internal/config"
	"fireplace/internal/presentation"
	"fireplace/internal/provision"
	"fireplace/internal/verify"
)

const usage = `usage:
  fp                          chat with claude (interactive)
  fp "message"                send one message and exit (unattended)
  fp --mode <mode> [message]  override the communication mode: interactive, reporting, unattended
  fp init [--claude path]     prepare this folder and check claude is available
  fp test                     check claude is available`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return converse(ctx, dir, nil)
	}
	switch {
	case args[0] == "init":
		return initialize(ctx, dir, args[1:])
	case args[0] == "test":
		return test(ctx, dir)
	case args[0] == "-h" || args[0] == "--help":
		fmt.Println(usage)
		return nil
	}
	return converse(ctx, dir, args)
}

func initialize(ctx context.Context, dir string, args []string) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	claudePath := flags.String("claude", "claude", "path or name of the claude executable")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cfg, location, err := provision.WorkingFolder(dir, *claudePath)
	if err != nil {
		return err
	}
	fmt.Println("wrote", location)
	return report(ctx, cfg)
}

func test(ctx context.Context, dir string) error {
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	return report(ctx, cfg)
}

func report(ctx context.Context, cfg config.Config) error {
	fmt.Println("checking", cfg.Path)
	result, err := verify.Claude(ctx, cfg)
	if err != nil {
		return fmt.Errorf("claude is not available: %w", err)
	}
	fmt.Printf("claude is available: %s · model %s · replied in %s\n", result.Version, result.Model, result.Elapsed)
	return nil
}

func converse(ctx context.Context, dir string, args []string) error {
	flags := flag.NewFlagSet("fp", flag.ContinueOnError)
	requested := flags.String("mode", "", "communication mode: interactive, reporting or unattended")
	if err := flags.Parse(args); err != nil {
		return err
	}
	message := strings.Join(flags.Args(), " ")
	mode, err := modeFor(message, *requested)
	if err != nil {
		return err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	session, err := claude.Start(ctx, cfg, communication.Protocol(mode, cfg.Structured()))
	if err != nil {
		return err
	}
	defer session.Close()
	return presentation.Run(session, presentation.Options{Prompt: message, Interactive: message == "", Mode: string(mode)})
}

func modeFor(message, requested string) (communication.Mode, error) {
	switch {
	case requested != "":
		return communication.Parse(requested)
	case message != "":
		return communication.Unattended, nil
	}
	return communication.Interactive, nil
}
