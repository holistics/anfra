// Command evals runs a coding agent, pi, on fixed tasks in the anfra sample
// repo, and scores what it made by running it.
//
// Each run compares arms, with one or more models. An arm is anfra built
// from a commit, with that commit's skills and AGENTS.md block, so two arms
// show what the change between their commits does to the agent:
//
//	go run ./evals run -model deepseek/deepseek-flash:max -arm with=agent-docs/mvp -arm without=main
//	go run ./evals score -anfra <anfra> -task running-revenue <repo>
//	go run ./evals report evals/runs/<run>
//
// Run it from the root of the anfra checkout. evals/README.md says what it
// needs and what it records.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "evals:", err)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("name a command: run, score or report. See evals/README.md")
	}
	switch args[0] {
	case "run":
		return runCommand(ctx, args[1:])
	case "score":
		return scoreCommand(ctx, args[1:])
	case "report":
		return reportCommand(args[1:])
	}
	return fmt.Errorf("unknown command %q: use run, score or report", args[0])
}
