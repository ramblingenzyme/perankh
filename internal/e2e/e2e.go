// Package e2e runs the tools' end-to-end tests: the testscript files in a
// package's testdata/script, each in its own temporary project.
package e2e

import (
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"
)

// Run runs every script. On top of testscript's own commands, scripts get
//
//	let NAME cmd args...
//
// which runs cmd and keeps what it printed in $NAME, for the random IDs
// ptah draws. $NL is a newline, which a script can't otherwise put in an
// argument. git runs as a fixed author, whatever the machine's config.
func Run(t *testing.T) {
	t.Helper()
	testscript.Run(t, testscript.Params{
		Dir: "testdata/script",
		Setup: func(env *testscript.Env) error {
			env.Vars = append(env.Vars, "NL=\n", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
				"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
			return nil
		},
		Cmds: map[string]func(*testscript.TestScript, bool, []string){
			"let": func(ts *testscript.TestScript, _ bool, args []string) {
				ts.Check(ts.Exec(args[1], args[2:]...))
				ts.Setenv(args[0], strings.TrimSpace(ts.ReadFile("stdout")))
			},
		},
	})
}
