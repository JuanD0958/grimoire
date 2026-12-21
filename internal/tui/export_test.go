package tui

import "time"

// FormatElapsed exposes formatElapsed to the black-box tests.
func FormatElapsed(d time.Duration) string { return formatElapsed(d) }
