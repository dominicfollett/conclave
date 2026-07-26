// Command conclave is both the runner daemon and the laptop client, selected by
// subcommand. One binary, one download on both machines.
package main

import (
	"fmt"
	"os"
)

const usage = `conclave — deploy small stateful apps as portable code-plus-state bundles

usage:
  conclave <command> [arguments]

server (runs on the Linux host):
  server               run the runner daemon

client (runs on the laptop):
  connect <host>       pair with a server
  ls                   list apps on the paired server
  load <bundle>        import and start a bundle on the server
  eject <name>         capture an app to a local bundle, then remove it from the server
  backup <name>        capture an app to a local bundle; the app keeps serving
  open <bundle>        explode a bundle into ./<name>/ for editing
  pack <name>          splice ./<name>/ back into its bundle
`

// commands are dispatched but not yet implemented; each lands in its own chapter.
var commands = map[string]bool{
	"server":  true,
	"connect": true,
	"ls":      true,
	"load":    true,
	"eject":   true,
	"backup":  true,
	"open":    true,
	"pack":    true,
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	cmd := os.Args[1]
	switch {
	case cmd == "-h", cmd == "--help", cmd == "help":
		fmt.Print(usage)
	case commands[cmd]:
		fmt.Fprintf(os.Stderr, "conclave %s: not implemented yet\n", cmd)
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "conclave: unknown command %q\n\n", cmd)
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}
