package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/sciuridae799/multi-review/internal/client"
	"github.com/sciuridae799/multi-review/internal/council"
	"github.com/sciuridae799/multi-review/internal/diff"
	"github.com/sciuridae799/multi-review/internal/schema"
)

const version = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("multi-review", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		staged      = fs.Bool("staged", false, "Review staged git diff (git diff --cached)")
		baseRef     = fs.String("base", "", "Review git diff against base ref (<ref>...HEAD)")
		diffFile    = fs.String("diff-file", "", "Read unified diff from file path ('-' for stdin)")
		demo        = fs.Bool("demo", false, "Run built-in offline demo without API keys")
		configPath  = fs.String("config", "", "Path to JSON configuration file")
		format      = fs.String("format", "markdown", "Output format: markdown or json")
		outPath     = fs.String("out", "", "Write rendered report to file instead of stdout")
		showAudit   = fs.Bool("audit", true, "Include post-adjudication Reviewer A/B/C -> model audit mapping")
		seedStr     = fs.String("seed", "", "Optional integer seed for deterministic anonymization shuffle")
		failOnBlock = fs.Bool("fail-on-block", false, "Exit with status 2 when final verdict is BLOCK")
		showVer     = fs.Bool("version", false, "Print version and exit")
	)

	fs.Usage = func() {
		fmt.Fprintf(stderr, "multi-review %s — 1-Chairman, 3-Worker adversarial multi-model code review CLI\n\n", version)
		fmt.Fprintf(stderr, "Usage:\n  multi-review [flags]\n\nFlags:\n")
		fs.PrintDefaults()
		fmt.Fprintf(stderr, "\nExamples:\n")
		fmt.Fprintf(stderr, "  multi-review --demo\n")
		fmt.Fprintf(stderr, "  multi-review --staged --config config.json\n")
		fmt.Fprintf(stderr, "  multi-review --base main --format json --out review.json\n")
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 1
	}

	if *showVer {
		fmt.Fprintf(stdout, "multi-review %s\n", version)
		return 0
	}

	outFmt := strings.ToLower(strings.TrimSpace(*format))
	if outFmt != "markdown" && outFmt != "json" {
		fmt.Fprintf(stderr, "error: unsupported --format %q (use markdown or json)\n", *format)
		return 1
	}

	var seedPtr *int64
	if strings.TrimSpace(*seedStr) != "" {
		v, err := strconv.ParseInt(strings.TrimSpace(*seedStr), 10, 64)
		if err != nil {
			fmt.Fprintf(stderr, "error: invalid --seed %q: %v\n", *seedStr, err)
			return 1
		}
		seedPtr = &v
	}

	ctx := context.Background()

	var (
		cfg       council.Config
		diffText  string
		completer client.Completer
		err       error
	)

	if *demo {
		cfg = council.DemoConfig(seedPtr, *showAudit)
		diffText = council.DemoDiff()
		completer = council.NewDemoCompleter()
	} else {
		cfg, err = council.LoadConfig(*configPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if seedPtr != nil {
			cfg.Seed = seedPtr
		}
		cfg.ShowAudit = *showAudit

		diffText, err = diff.Collect(ctx, diff.Options{
			Staged:   *staged,
			BaseRef:  *baseRef,
			DiffFile: *diffFile,
			Stdin:    stdin,
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		completer = client.NewOpenAIClient()
	}

	runner, err := council.NewRunner(cfg, completer)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	report, err := runner.Run(ctx, diffText)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var rendered string
	switch outFmt {
	case "json":
		rendered, err = council.RenderJSON(report)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
	default:
		rendered = council.RenderMarkdown(report, *showAudit)
	}

	if strings.TrimSpace(*outPath) != "" {
		if err := os.WriteFile(*outPath, []byte(rendered), 0o644); err != nil {
			fmt.Fprintf(stderr, "error: write report to %q: %v\n", *outPath, err)
			return 1
		}
	} else {
		fmt.Fprint(stdout, rendered)
	}

	if *failOnBlock && report.Verdict == schema.VerdictBlock {
		return 2
	}
	return 0
}
