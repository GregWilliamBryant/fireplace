package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/claude"
	"github.com/GregWilliamBryant/fireplace/internal/communication"
	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/presentation"
	"github.com/GregWilliamBryant/fireplace/internal/provision"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
	"github.com/GregWilliamBryant/fireplace/internal/verify"
)

const synopsis = `usage: fp [flags] [message]
       fp -spec name [-iterations n]    loop over a spec until it is Complete (unattended)
       fp -auto [-dry-run] [-iterations n]
                                        run eligible specs one after another (unattended)
       fp -prs                          list queued and in-review pull requests
       fp -prs -raise                   evaluate the pull request queue now and raise what the rules allow
       fp -prs -queue -title t -spec name [-body text | -body-file path] [-base b] [-branch b]
                                        queue a finished branch for raising (never opens a pull request itself)
       fp -specs                        list the specs in .local/specs, unfinished first
       fp -detail                       browse the recorded iterations' context and cache use (terminal only)
       fp [flags] init [-claude path]   prepare this folder, add the safety baseline and check claude
       fp [flags] test                  check claude is available
       fp hook                          answer a Claude Code PreToolUse hook (run by claude)

With no flags or arguments, fp chats with claude interactively. A message
argument sends it once and exits (unattended). -spec runs up to -iterations
fresh sessions on .local/specs/<name>/spec.md, stopping when its State is
Complete, when it needs direction or when claude fails. -specs shows each spec's
state, milestone and tasks done.

-auto loops over every spec that is Todo or In progress, one at a time: In
progress first, then by roadmap milestone, then by name. A spec with an
"**After:** name, name" line waits until those are Complete. It needs a git
working tree with no uncommitted changes. -dry-run shows the order and starts
nothing. -iterations applies to each spec.

Config: ~/.config/tools/fireplace/config.json, overridden by
<repo>/.local/tools/fireplace/config-local.json. Missing config means defaults.

flags:`

// errUsage marks an error whose usage text has already been printed.
var errUsage = errors.New("invalid usage")

func main() {
	switch err := run(os.Args[1:]); {
	case err == nil || errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errUsage):
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	return nil
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("fp", flag.ContinueOnError)
	requested := flags.String("mode", "", "override the communication mode: interactive, reporting or unattended (default: interactive for chat, unattended for a message)")
	spec := flags.String("spec", "", "loop over the named spec in .local/specs")
	iterations := flags.Int("iterations", loop.DefaultLimit, "most iterations a -spec run, or each -auto spec, makes")
	auto := flags.Bool("auto", false, "run eligible specs one after another until none is left")
	dryRun := flags.Bool("dry-run", false, "with -auto, show the order and the specs skipped, and start nothing")
	list := flags.Bool("specs", false, "list the specs in .local/specs with their state and tasks done")
	detail := flags.Bool("detail", false, "browse the recorded loop iterations' context and cache use in detail mode")
	prsFlag := flags.Bool("prs", false, "work on the pull request queue (with -raise: evaluate it now and raise what the rules allow)")
	raise := flags.Bool("raise", false, "with -prs, evaluate the queue now and raise what the rules allow")
	queue := flags.Bool("queue", false, "with -prs, queue the branch for raising (needs -title and -spec)")
	title := flags.String("title", "", "with -prs -queue, the pull request title")
	body := flags.String("body", "", "with -prs -queue, the pull request body")
	bodyFile := flags.String("body-file", "", "with -prs -queue, read the pull request body from this file")
	base := flags.String("base", "", "with -prs -queue, the base branch (default: nearest queued ancestor, else the default branch)")
	branch := flags.String("branch", "", "with -prs -queue, the branch to queue (default: the checked-out branch)")
	flags.Usage = func() {
		_, _ = fmt.Fprintln(flags.Output(), synopsis)
		flags.PrintDefaults()
	}
	if err := parse(flags, args); err != nil {
		return err
	}
	rest := flags.Args()
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	// Flag parsing stops at the first argument, so a -spec or -specs after a
	// message would otherwise be sent to claude as part of it. After "--" it is
	// meant to be.
	parsed := len(args) - len(rest)
	literal := parsed > 0 && args[parsed-1] == "--"
	trailingSpec := !literal && len(rest) > 1 && slices.ContainsFunc(rest[1:], isSpecFlag)
	switch {
	case trailingSpec:
		return usageError(flags, "-spec, -specs, -auto and -dry-run go before any message, or after -- to be part of it")
	case *raise && !*prsFlag:
		return usageError(flags, "-raise applies only with -prs")
	case *queue && (!*prsFlag || *raise || len(rest) > 0 || given["mode"] || given["iterations"] || given["auto"] || given["dry-run"] || *list):
		return usageError(flags, "-queue goes with -prs, -title and -spec, and no other mode")
	case *prsFlag && *queue:
		return queueBranch(os.Stdout, dir, queueRequest{Title: *title, Body: *body, BodyFile: *bodyFile, Base: *base, Branch: *branch, Spec: *spec})
	case *prsFlag && (len(rest) > 0 || given["mode"] || given["spec"] || given["iterations"] || given["auto"] || given["dry-run"] || *list):
		return usageError(flags, "-prs takes -raise or -queue and nothing else")
	case *prsFlag && !*raise:
		return listPRs(ctx, os.Stdout, dir)
	case *prsFlag:
		return raiseNow(ctx, os.Stdout, dir)
	case *detail && (len(rest) > 0 || len(given) > 1):
		return usageError(flags, "-detail takes no message, command or other flag")
	case *detail:
		return browseIterations(os.Stdin, os.Stdout, dir)
	case *list && (len(rest) > 0 || given["mode"] || given["spec"] || given["iterations"] || given["auto"] || given["dry-run"]):
		return usageError(flags, "-specs takes no message, command or other flag")
	case *list:
		return listSpecs(os.Stdout, dir)
	case given["spec"] && (len(rest) > 0 || given["mode"]):
		return usageError(flags, "-spec takes no message, command or -mode")
	case *auto && (len(rest) > 0 || given["mode"] || given["spec"]):
		return usageError(flags, "-auto takes no message, command, -spec or -mode")
	case *dryRun && !*auto:
		return usageError(flags, "-dry-run applies only with -auto")
	case given["iterations"] && !given["spec"] && !*auto:
		return usageError(flags, "-iterations applies only with -spec or -auto")
	case *iterations < 1:
		return usageError(flags, "-iterations must be at least 1")
	case *dryRun:
		return planAuto(os.Stdout, dir)
	case *auto:
		return runAuto(ctx, os.Stdout, dir, *iterations)
	case given["spec"]:
		return runSpec(ctx, os.Stdout, dir, *spec, *iterations)
	}
	if len(rest) > 0 {
		switch rest[0] {
		case "init":
			return initialize(ctx, dir, rest[1:])
		case "test":
			return test(ctx, dir)
		case "hook":
			if len(rest) == 1 {
				return claude.Hook(os.Stdin, os.Stdout, hooked)
			}
		}
	}
	return converse(ctx, dir, strings.Join(rest, " "), *requested)
}

func isSpecFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return slices.Contains([]string{"-spec", "--spec", "-specs", "--specs", "-auto", "--auto", "-dry-run", "--dry-run"}, name)
}

func usageError(flags *flag.FlagSet, message string) error {
	_, _ = fmt.Fprintln(flags.Output(), message)
	flags.Usage()
	return errUsage
}

func initialize(ctx context.Context, dir string, args []string) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	claudePath := flags.String("claude", "", "path or name of the claude executable (default claude)")
	flags.Usage = func() {
		_, _ = fmt.Fprintln(flags.Output(), "usage: fp init [-claude path]\n\nWrites the project-local config (.local/tools/fireplace/config-local.json), and adds the\nsafety baseline to .claude/settings.json and .claude/hooks/ in this folder. Existing\nentries are kept.\n\nflags:")
		flags.PrintDefaults()
	}
	if err := parse(flags, args); err != nil {
		return err
	}
	if err := installBaseline(dir); err != nil {
		return err
	}
	cfg, location, wrote, err := provision.WorkingFolder(dir, *claudePath)
	if err != nil {
		return err
	}
	if wrote {
		fmt.Println("wrote", location)
	} else {
		fmt.Println("kept", location)
	}
	return report(ctx, cfg)
}

func installBaseline(dir string) error {
	done, err := claude.Install(dir)
	if err != nil {
		return err
	}
	if done.HookExists {
		fmt.Println("kept", done.HookFile, "(already there, left unchanged)")
	} else {
		fmt.Println("wrote", done.HookFile)
	}
	if done.Added > 0 || done.Hooked {
		hook := "hook already registered"
		if done.Hooked {
			hook = "registered the hook"
		}
		fmt.Printf("updated %s: added %d deny rules, %s\n", done.Settings, done.Added, hook)
	} else {
		fmt.Println("kept", done.Settings, "(baseline already in place)")
	}
	if _, err := exec.LookPath("fp"); err != nil {
		fmt.Println("warning: fp is not on PATH, so the hook cannot run; install it with make install")
	}
	return nil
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

func converse(ctx context.Context, dir, message, requested string) error {
	mode, err := modeFor(message, requested)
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
	defer func() { _ = session.Close() }()
	opts := presentation.Options{Prompt: message, Interactive: message == "", Mode: string(mode), Context: ctx}
	if isTerminal(os.Stdout) {
		opts.Terminal = true
		opts.Specs = presentation.SpecSource{
			List: func() ([]loop.Listed, error) { return loop.List(dir) },
			Start: func(ctx context.Context, name string) error {
				return runSpec(ctx, os.Stdout, dir, name, loop.DefaultLimit)
			},
		}
		opts.Usage = usage.NewReader(func(ctx context.Context) (usage.Reading, error) {
			return claude.ReadUsage(ctx, cfg.Path)
		}, time.Now).Read
	}
	return presentation.Run(session, opts)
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
