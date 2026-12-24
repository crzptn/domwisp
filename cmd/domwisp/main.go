// Command domwisp runs the browser CLI.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/crzptn/domwisp/cmd"
)

// Release builds set these with Go linker flags.
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func main() {
	root := cmd.NewRootCommandWithVersion(version, commit, date)
	root.SetArgs(compatibleArgs(os.Args[1:]))
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Accept the original flag package's single-dash spellings at the binary boundary.
func compatibleArgs(args []string) []string {
	args = append([]string{}, args...)
	for i, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--":
			return args
		case "-origin", "-allow-external", "-allow-post", "-profile", "-help":
			args[i] = "-" + arg
		}
	}
	return args
}
