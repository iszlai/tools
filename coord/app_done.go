package main

// S11 Done. Owned by the S11 agent.

import "github.com/iszlai/tools/coord/internal/done"

// DoneTask closes a finished task: if capture is set and the session is live, the worker is asked to file a
// vault note and finalise handoff.md first (blocks until it goes idle or done.CaptureTimeout). Then the tmux
// session is killed, the worktree removed (branch kept), the th issue marked done, the stage set to done and
// its inbox items resolved. A dirty worktree stops it with an error; fix that and run it again.
func (a *App) DoneTask(id string, capture bool) error {
	return done.New(a.tasks).Done(a.ctx, id, capture)
}
