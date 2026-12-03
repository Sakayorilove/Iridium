package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// ir sh and ir cp: ir api's two calls an agent makes most, short (kumo, 2026-12-03), here and at
// another computer alike (remote.go): the same routes, the same rights.

const shUsage = `usage: ir sh <computer>[:<dir>] [--] <command line>
  a command line at that computer (host: Iridium's own; its name or id), in dir (else its home),
  its output as it comes, its exit code ir's (POST internal/machines/{id}/shell, --wait)
`

const cpUsage = `usage: ir cp <from> <to>
  a file copied: each a path at Iridium's own computer, or <computer>:<path> (POST internal/files/copy);
  run again to resume
`

// cmdSh is ir sh.
func cmdSh(e *env, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(e.out, shUsage)
		return exitDone
	}
	at, rest := args[0], args[1:]
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		fmt.Fprint(e.err, shUsage)
		return exitError
	}
	machine, dir, _ := strings.Cut(at, ":")
	if machine == "" {
		fmt.Fprint(e.err, shUsage)
		return exitError
	}
	a := []string{"POST", "internal/machines/" + url.PathEscape(machine) + "/shell", "line:=" + jsonString(strings.Join(rest, " ")), "--wait"}
	if dir != "" {
		a = append(a, "cwd:="+jsonString(dir))
	}
	return cmdAPI(e, a)
}

// cmdCp is ir cp.
func cmdCp(e *env, args []string) int {
	if len(args) != 2 {
		w, code := e.err, exitError
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			w, code = e.out, exitDone
		}
		fmt.Fprint(w, cpUsage)
		return code
	}
	return cmdAPI(e, []string{"POST", "internal/files/copy", "from:=" + jsonString(args[0]), "to:=" + jsonString(args[1])})
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
