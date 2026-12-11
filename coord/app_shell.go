package main

import "os"

// ShellSession is the tmux session behind the bottom terminal drawer: a plain login shell for
// things like `gcloud auth login` that the user runs themselves.
const ShellSession = "coord-shell"

// EnsureShell starts the drawer's shell session in the home dir if needed and returns its name.
func (a *App) EnsureShell() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return ShellSession, a.terms.EnsureSession(ShellSession, home)
}
