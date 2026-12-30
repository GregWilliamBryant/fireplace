package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GregWilliamBryant/fireplace/internal/claude"
	"github.com/GregWilliamBryant/fireplace/internal/communication"
	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/prs"
)

// agentResolver resolves a reflow conflict by running the agent in a temporary
// worktree of the one branch. The agent never sees another branch's checkout;
// fp verifies the result and pushes it without force.
type agentResolver struct {
	dir    string
	cfg    config.Config
	git    prs.Git
	verify prs.Verifier
}

// resolveTurn is what the agent is told: the conflict, the change and why.
type resolveTurn struct {
	Branch   string `json:"branch"`
	From     string `json:"from"`
	Number   int    `json:"pullRequest,omitempty"`
	Conflict string `json:"conflict"`
	Change   string `json:"change"`
	Reason   string `json:"reason,omitempty"`
}

func (r *agentResolver) Resolve(ctx context.Context, c prs.Conflict) error {
	wt, cleanup, err := r.git.Workspace(ctx, c.Branch, c.From)
	if err != nil {
		return err
	}
	defer cleanup()
	// The reason is the discussion of the pull request that changed; without
	// gh the commits still say what changed.
	var reason string
	if c.FromNumber > 0 {
		reason, _ = prs.GH{}.Discussion(ctx, c.FromNumber)
	}
	turn, err := json.Marshal(resolveTurn{
		Branch: c.Branch, From: c.From, Number: c.Number, Conflict: c.Why,
		Change: r.git.Change(ctx, c.Branch, c.From),
		Reason: reason,
	})
	if err != nil {
		return err
	}
	cfg := r.cfg
	cfg.Schema = loop.Schema()
	appended := communication.Protocol(communication.Unattended, true) + "\n\n" + communication.Resolve(c.Branch, c.From)
	if _, err := claude.Iterate(ctx, cfg, appended, wt, string(turn), func(event.Event) {}, recorder{place: func(d *danger.Danger) { d.Spec = "reflow" }}); err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	return r.git.Publish(ctx, wt, c.Branch, c.From, r.verify)
}
