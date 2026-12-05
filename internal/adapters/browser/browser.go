// Package browser opens URLs with the OS handler (macOS `open`, else xdg-open).
package browser

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// System opens URLs in the default browser.
type System struct{}

var _ ports.Browser = System{}

// Open implements ports.Browser. Only https URLs are opened.
func (System) Open(url string) error {
	if !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("refusing to open non-https URL")
	}
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	return exec.Command(bin, url).Start()
}
