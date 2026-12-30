package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

const lintUsage = "usage: grimoire workflow lint <dir> [--json]\n       grimoire workflow audit-show <audit.yaml>"

// runWorkflow is the hidden `grimoire workflow …` command group: `lint`
// (used by the workflow creator, the install step and CI) and `audit-show`
// (used by the workflow auditor).
func runWorkflow(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "lint":
			return runLint(args[1:], stdout, stderr)
		case "audit-show":
			return runAuditShow(args[1:], stdout, stderr)
		}
	}
	fmt.Fprintln(stderr, lintUsage)
	return 2
}

// runLint lints one workflow folder. It writes nothing, creates no home and
// takes no lock. Exit codes: 0 no errors (warnings allowed), 1 errors,
// 2 usage error or an unreadable folder.
func runLint(args []string, stdout, stderr io.Writer) int {
	var dir string
	asJSON, flagsDone := false, false
	for _, a := range args {
		switch {
		case a == "--" && !flagsDone:
			flagsDone = true
		case a == "--json" && !flagsDone:
			asJSON = true
		case strings.HasPrefix(a, "-") && a != "-" && !flagsDone:
			fmt.Fprintf(stderr, "grimoire workflow lint: unknown flag %q\n%s\n", a, lintUsage)
			return 2
		case dir == "":
			dir = a
		default:
			fmt.Fprintf(stderr, "grimoire workflow lint: unexpected argument %q\n%s\n", a, lintUsage)
			return 2
		}
	}
	if dir == "" {
		fmt.Fprintln(stderr, lintUsage)
		return 2
	}
	home, err := fsstore.DefaultHomeDir()
	if err != nil {
		home = "" // shared protocols from the home are optional
	}
	in, err := fsstore.LintLoad(dir, home)
	if err != nil {
		fmt.Fprintln(stderr, "grimoire workflow lint:", err)
		return 2
	}
	findings := workflow.Lint(in)
	errs, warns := 0, 0
	for _, f := range findings {
		if f.Severity == workflow.SeverityError {
			errs++
		} else {
			warns++
		}
	}
	if asJSON {
		if findings == nil {
			findings = []workflow.Finding{}
		}
		b, _ := json.Marshal(struct {
			Findings []workflow.Finding `json:"findings"`
			Errors   int                `json:"errors"`
			Warnings int                `json:"warnings"`
		}{findings, errs, warns})
		fmt.Fprintln(stdout, string(b))
	} else {
		for _, f := range findings {
			stage := f.Stage
			if stage == "" {
				stage = "-"
			}
			fmt.Fprintf(stdout, "%s  %s  %s  %s\n", f.Severity, f.Rule, stage, f.Message)
		}
		fmt.Fprintf(stdout, "%d errors, %d warnings\n", errs, warns)
	}
	if errs > 0 {
		return 1
	}
	return 0
}
