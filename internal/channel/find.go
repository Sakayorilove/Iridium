package channel

// Found is a message found by its words: Key, its place in the index (store.Found).
type Found struct {
	Message
	Key int64
}

// Find are the messages of channels (nil: every channel) that have all of words, the latest
// first, at most limit; before > 0: those before Key before (store.FindMessages). One query
// over the index, whatever the number of channels: what a person's search and an agent's
// recall both ask.
func (s *Service) Find(channels []string, words string, before int64, limit int) ([]Found, error) {
	rows, err := s.st.FindMessages(channels, words, before, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Found, len(rows))
	for i, r := range rows {
		out[i] = Found{Message: read(r.ChannelMessage), Key: r.Key}
	}
	return out, nil
}
