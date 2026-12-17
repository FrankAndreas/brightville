// Package startup is what the server checks and says before it takes requests (main.py's lifespan).
package startup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/brightville/backend-go/internal/config"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/local"
)

// Run refuses a database made in the other mode, then says how people log in: with the hub, without a login (local
// mode, with the names), or not at all.
func Run(ctx context.Context, conn *sql.DB) error {
	if err := checkMode(ctx, conn); err != nil {
		return err
	}
	switch {
	case config.HubEnabled():
		slog.Info(fmt.Sprintf("Login: the family hub at %s", (&hub.Client{}).HubURL()))
	case !local.Enabled():
		slog.Error("Neither HUB_URL nor LOCAL_MODE=1 is set: nobody can play. Set HUB_URL (see docs/deploy-nas.md)")
	default:
		var names []string
		for _, p := range local.People() {
			names = append(names, fmt.Sprintf("%s (%s)", p.Name, p.Role))
		}
		slog.Warn(fmt.Sprintf("No HUB_URL: playing without a login. Anybody who opens the page can pick: %s",
			strings.Join(names, ", ")))
	}
	return nil
}

// checkMode refuses to start on a database made in the other mode (db.ClaimMode): the people's numbers wouldn't match.
func checkMode(ctx context.Context, conn *sql.DB) error {
	var mode string
	switch {
	case config.HubEnabled():
		mode = "hub"
	case local.Enabled():
		mode = "local"
	default:
		return nil
	}
	madeIn, err := db.ClaimMode(ctx, conn, mode)
	if err != nil {
		return fmt.Errorf("the mode of the database: %w", err)
	}
	if madeIn == mode {
		return nil
	}
	path, err := db.Path()
	if err != nil {
		return err
	}
	slog.Error(fmt.Sprintf(
		"The database %s was made %s, and this start is %s: its people's numbers don't match, so the Stars would"+
			" go to the wrong person. Start with an empty data folder (keep the old database aside), or, only when the"+
			" database holds nothing worth keeping, delete its 'mode' row from the table settings",
		path, ifElse(madeIn == "hub", "with the family hub", "without the family hub (LOCAL_MODE)"),
		ifElse(mode == "hub", "with the family hub", "without it (LOCAL_MODE)")))
	return errors.New("The database was made in the other mode (see the line above)")
}

func ifElse(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}
