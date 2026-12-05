package store

import (
	"encoding/json"

	"github.com/kumoSleeping/iridium/internal/search"
)

// Found is a message found by its words (FindMessages): Key, its place in the index, newer
// higher; the next page is the one before the last Key given.
type Found struct {
	ChannelMessage
	Key int64
}

// FindMessages are the messages that have all of words (search.Query), the latest first, at
// most limit of them, in one query over the index (channel_fts): of channels (nil: every
// channel), of every kind but notes (Iridium's own lines), not gone; before > 0: only those
// whose Key is lower. None for words with no term.
func (s *Store) FindMessages(channels []string, words string, before int64, limit int) ([]Found, error) {
	q := search.Query(words)
	out := []Found{}
	if q == "" || channels != nil && len(channels) == 0 {
		return out, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if before <= 0 {
		before = 1 << 62
	}
	where, args := "", []any{q, before}
	if channels != nil {
		list, _ := json.Marshal(channels)
		where = ` AND m.channel IN (SELECT value FROM json_each(?))`
		args = append(args, string(list))
	}
	args = append(args, limit)
	// The index walked newest first (FTS5 gives rowid DESC as it is kept), each match looked up by
	// its rowid: CROSS JOIN keeps the planner from starting at the messages' table.
	rows, err := s.db.Query(`SELECT f.rowid, m.channel, m.seq, m.author, m.name, m.kind, m.text, m.data, m.ref, m.origin, m.hop, m.at, m.edited_at, m.gone
		FROM channel_fts f CROSS JOIN channel_messages m ON m.rowid = f.rowid
		WHERE f.terms MATCH ? AND f.rowid < ? AND m.gone = 0 AND m.kind != 'note'`+where+`
		ORDER BY f.rowid DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Found
		var hop int
		m := &f.ChannelMessage
		if err := rows.Scan(&f.Key, &m.Channel, &m.Seq, &m.Author, &m.Name, &m.Kind, &m.Text, &m.Data, &m.Ref, &m.Origin, &hop, &m.At, &m.Edited, &m.Gone); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
