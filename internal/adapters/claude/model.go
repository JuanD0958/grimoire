package claude

import "strings"

// ConfiguredModel returns the model a session is configured with in the
// runtime's extra arguments (`--model <name>` or `--model=<name>`), or "" when
// none is set. The last one wins, as it does on the command line.
func ConfiguredModel(extraArgs []string) string {
	model := ""
	for i := 0; i < len(extraArgs); i++ {
		a := extraArgs[i]
		switch {
		case a == "--model" && i+1 < len(extraArgs):
			model = extraArgs[i+1]
			i++
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
		}
	}
	return strings.TrimSpace(model)
}
