package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kumoSleeping/iridium/internal/channel"
	"github.com/kumoSleeping/iridium/internal/config"
	"github.com/kumoSleeping/iridium/internal/session"
	"github.com/kumoSleeping/iridium/internal/store"
)

// noOwn clears what an older Iridium kept under a session's id as its own channel (docs/route.md
// "升级", store.NoOwn): an upgrade step after the sessions are loaded (AfterLoad), after moveOwn.
// The report is kept as text in the state folder (iridium.noown.txt) and a line of the log says
// what was cleared. One that failed left the database as it was: the daemon starts all the same,
// and tries again at its next start.
func noOwn(cfg config.Config, m *session.Manager, logf func(string, ...any)) error {
	d := store.OwnDefaults{Everyone: channel.Everyone, PersonRow: channel.PersonRow, AgentOn: channel.EncodeTriggers(channel.EveryoneOn)}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rowed, err := m.Rowed(ctx)
	if err != nil {
		// Not known which have a row: none of the channels made for them is archived.
		logf("server: the sessions on disk: %v; no channel archived for want of its session's row", err)
		rowed = nil
	}
	rep, err := m.Store().NoOwn(d, session.NewChannelID, m.Known, rowed, func(id string) store.OwnInfo {
		title, cwd, machine := m.Told(id)
		return store.OwnInfo{Name: title, Cwd: cwd, Machine: machine}
	})
	if rep != nil {
		text := rep.Text()
		if err != nil {
			text += "not done: " + err.Error() + "\n"
		}
		if werr := os.WriteFile(filepath.Join(cfg.StatePath(), "iridium.noown.txt"), []byte(text), 0o600); werr != nil {
			logf("server: the report of the sessions' own channels cleared: %v", werr)
		}
		if err == nil {
			n := 0
			for _, c := range rep.Deleted {
				n += c
			}
			logf("server: %d session ids cleared as channels: %d rows deleted, %d logs with a person's words moved to channels, %d channels archived, %d ids left (the copy before: %s)", rep.IDs, n, len(rep.Moved), len(rep.Hidden), len(rep.Left), rep.Backup)
		}
	}
	if err != nil {
		return fmt.Errorf("the sessions' own channels were not cleared, the database is as it was: %w (the report: iridium.noown.txt)", err)
	}
	return nil
}
