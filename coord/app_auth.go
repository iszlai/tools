package main

import (
	"context"
	"sync"
	"time"

	"github.com/iszlai/tools/coord/internal/auth"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// S10 auth preflight: check gcloud / ADC / MCP at startup and every 15 min and emit
// "auth:status". coord never runs gcloud auth commands; the banner shows them for the user to copy.

var authState struct {
	sync.Mutex
	last auth.Status
}

func (a *App) startAuth(ctx context.Context) {
	go func() {
		a.RecheckAuth()
		t := time.NewTicker(15 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.RecheckAuth()
			}
		}
	}()
}

// AuthStatus returns the last check result (checkedAt is zero before the first check finishes).
func (a *App) AuthStatus() auth.Status {
	authState.Lock()
	defer authState.Unlock()
	return authState.last
}

// RecheckAuth runs all checks now, stores the result and emits it as "auth:status".
func (a *App) RecheckAuth() auth.Status {
	st := auth.Run(a.ctx, a.tasks.Config())
	authState.Lock()
	authState.last = st
	authState.Unlock()
	runtime.EventsEmit(a.ctx, "auth:status", st)
	return st
}

// ReauthMCP runs the MCP reauth command (only on the user's click) and returns its output.
func (a *App) ReauthMCP() (string, error) { return auth.Reauth(a.ctx, a.tasks.Config()) }

// ConfirmMCPAuth records that the user reauthed the MCP today, then rechecks.
func (a *App) ConfirmMCPAuth() (auth.Status, error) {
	if err := auth.Confirm(a.tasks.Config()); err != nil {
		return auth.Status{}, err
	}
	return a.RecheckAuth(), nil
}
