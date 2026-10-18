//go:build !windows

package system

import (
	"fmt"
	"os"
)

// ShowError prints the message: development builds run from a terminal.
func ShowError(title, text string) {
	fmt.Fprintf(os.Stderr, "%s\n\n%s\n", title, text)
}
