package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// runAuditShow prints an audit.yaml the way Grimoire will read it: the score
// and bands Grimoire computes, the dimensions worst first and the findings
// ranked. The workflow auditor runs it to show the developer the table and to
// check the file. It writes nothing, creates no home and takes no lock. Exit
// codes: 0 the audit can be accepted, 1 it has problems (listed first, the table
// follows when the file could be read), 2 usage error or unreadable file.
func runAuditShow(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || len(args[0]) == 0 || args[0][0] == '-' {
		fmt.Fprintln(stderr, lintUsage)
		return 2
	}
	fi, err := os.Lstat(args[0])
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > workflow.MaxAuditFileBytes {
		fmt.Fprintf(stderr, "grimoire workflow audit-show: %s is not a readable audit file (a regular file of at most %d KiB)\n", workflow.SafeText(args[0]), workflow.MaxAuditFileBytes>>10)
		return 2
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "grimoire workflow audit-show:", err)
		return 2
	}
	report, err := fsstore.ParseAuditYAML(data)
	if err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintln(stdout, "problem:", workflow.SafeText(line))
		}
		return 1
	}
	problems := report.Validate()
	for _, p := range problems {
		fmt.Fprintln(stdout, "problem:", workflow.SafeText(p))
	}
	fmt.Fprint(stdout, report.Sanitized().PlainSummary())
	if len(problems) > 0 {
		return 1
	}
	return 0
}
