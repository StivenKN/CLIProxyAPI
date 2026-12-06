package auth

import (
	"context"
	"testing"
	"time"

	internalconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

// A credential with a cooldown left on the client-facing model name, and an
// alias that now sends that name to a healthy upstream model, must be usable
// under every selector. Reset-first rechecked availability with the
// client-facing name and refused it until the stale cooldown expired.
func TestManagerExecuteIgnoresCooldownOnAliasedRouteName(t *testing.T) {
	for name, newSelector := range map[string]func() Selector{
		"round-robin": func() Selector { return &RoundRobinSelector{} },
		"fill-first":  func() Selector { return &FillFirstSelector{} },
		"reset-first": func() Selector { return &ResetFirstSelector{} },
	} {
		t.Run(name, func(t *testing.T) {
			const provider, route, upstream = "antigravity", "reset-first-alias-route", "reset-first-alias-upstream"
			m := NewManager(nil, newSelector(), nil)
			m.RegisterExecutor(&aliasRoutingExecutor{id: provider})
			m.SetOAuthModelAlias(map[string][]internalconfig.OAuthModelAlias{
				provider: {{Name: upstream, Alias: route, Fork: true}},
			})
			now := time.Now()
			staleUntil := now.Add(48 * time.Hour)
			auth := &Auth{ID: "reset-first-alias-" + name, Provider: provider, Status: StatusActive,
				ModelStates: map[string]*ModelState{
					upstream: {Status: StatusActive},
					route: {Status: StatusError, Unavailable: true, NextRetryAfter: staleUntil,
						Quota: QuotaState{Exceeded: true, Reason: "quota", NextRecoverAt: staleUntil}},
				}}
			updateAggregatedAvailability(auth, now)
			if _, err := m.Register(context.Background(), auth); err != nil {
				t.Fatalf("Register: %v", err)
			}
			reg := registry.GetGlobalRegistry()
			reg.RegisterClient(auth.ID, provider, []*registry.ModelInfo{{ID: route}, {ID: upstream}})
			t.Cleanup(func() { reg.UnregisterClient(auth.ID) })
			m.RefreshSchedulerEntry(auth.ID)

			resp, err := m.Execute(context.Background(), []string{provider}, cliproxyexecutor.Request{Model: route}, cliproxyexecutor.Options{})
			if err != nil {
				t.Fatalf("Execute error = %v", err)
			}
			if got := string(resp.Payload); got != upstream {
				t.Fatalf("upstream model = %q, want %q", got, upstream)
			}
		})
	}
}
