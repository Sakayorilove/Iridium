package store

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/kumoSleeping/iridium/internal/api"
)

// oldEvents are the names an event entry of a subscription had before the ones of now
// (api.Events): "recv", "script" and "on" (2026-11-23) are "wake", "people" is "join".
var oldEvents = map[string]string{"recv": "wake", "script": "wake", "on": "wake", "people": "join"}

// eventsNow is the subscriptions raw (api.Trigger, as JSON) with their events named as now,
// each once; changed false when they are so already, or raw is no list of them.
func eventsNow(raw string) (string, bool) {
	var on []api.Trigger
	if json.Unmarshal([]byte(raw), &on) != nil {
		return raw, false
	}
	changed := false
	for i, t := range on {
		if len(t.Event) == 0 {
			continue
		}
		var evs []string
		for _, e := range t.Event {
			n := strings.TrimSpace(e)
			if now, ok := oldEvents[n]; ok {
				n = now
			}
			if n != e || slices.Contains(evs, n) {
				changed = true
			}
			if !slices.Contains(evs, n) {
				evs = append(evs, n)
			}
		}
		on[i].Event = evs
	}
	if !changed {
		return raw, false
	}
	b, err := json.Marshal(on)
	if err != nil {
		return raw, false
	}
	return string(b), true
}

// eventsOfNow names the events of every subscription kept as now (eventsNow): the agents'
// (channel_members), the scripts' (channel_scripts), and those of the agents a channel archived
// (meta "archived:<channel>/<member>": {"on": …}).
func eventsOfNow(tx *sql.Tx) error {
	rewrite := func(sel, upd string) error {
		rows, err := tx.Query(sel)
		if err != nil {
			return err
		}
		type change struct {
			raw  string
			keys []any
		}
		var todo []change
		for rows.Next() {
			var a, b, raw string
			if err := rows.Scan(&a, &b, &raw); err != nil {
				rows.Close()
				return err
			}
			if now, ok := eventsNow(raw); ok {
				todo = append(todo, change{now, []any{a, b}})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range todo {
			if _, err := tx.Exec(upd, append([]any{c.raw}, c.keys...)...); err != nil {
				return err
			}
		}
		return nil
	}
	if err := rewrite(`SELECT channel, member, triggers FROM channel_members WHERE member LIKE 'agent:%'`,
		`UPDATE channel_members SET triggers = ? WHERE channel = ? AND member = ?`); err != nil {
		return err
	}
	if err := rewrite(`SELECT channel, name, triggers FROM channel_scripts`,
		`UPDATE channel_scripts SET triggers = ? WHERE channel = ? AND name = ?`); err != nil {
		return err
	}
	// An archived agent's: its "on" within the value, the rest as it is.
	rows, err := tx.Query(`SELECT key, value FROM meta WHERE key LIKE 'archived:%' AND value != ''`)
	if err != nil {
		return err
	}
	kept := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return err
		}
		kept[k] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for k, v := range kept {
		var obj map[string]json.RawMessage
		if json.Unmarshal([]byte(v), &obj) != nil || obj["on"] == nil {
			continue
		}
		now, ok := eventsNow(string(obj["on"]))
		if !ok {
			continue
		}
		obj["on"] = json.RawMessage(now)
		b, err := json.Marshal(obj)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE meta SET value = ? WHERE key = ?`, string(b), k); err != nil {
			return err
		}
	}
	return nil
}
