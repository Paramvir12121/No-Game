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

// AskYesNo prints the question and answers No: a terminal build asks no
// questions.
func AskYesNo(title, text string) bool {
	ShowError(title, text)
	return false
}

// ShowInfo prints the message.
func ShowInfo(title, text string) {
	fmt.Printf("%s\n\n%s\n", title, text)
}
