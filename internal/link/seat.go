package link

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// A seat (kumo, 2026-12-05: an agent of another Iridium is added to a channel as an agent is,
// any number of them, each by its own name, not checked in once as a person): at B, a login of
// A's app made by B for one channel, "<the offered login>~<six letters>" and then what wakes
// it beside its @: nothing (only its @), "~all" (what any person there says) or "~u<hash>"
// (what one person says: UserHash of B's ID for them). A, hearing as such a login, runs the
// offer it is of: its own channel here, its own session. Both sides read the ID alike; A keeps
// nothing of it.
var seatRE = regexp.MustCompile(`^(.+)~([a-z0-9]{6})(~all|~u[0-9a-f]{8})?$`)

// Seat is login as a seat: the offered login it is of and what wakes it beside its @ ("",
// "all", "u<hash>"). ok false: no seat (an offered login itself, a person).
func Seat(login string) (base, wake string, ok bool) {
	m := seatRE.FindStringSubmatch(login)
	if m == nil {
		return "", "", false
	}
	return m[1], strings.TrimPrefix(m[3], "~"), true
}

// SeatID is the ID of a seat of offered login base with letters (six, a-z0-9) and wake as Seat
// gives it.
func SeatID(base, letters, wake string) string {
	id := base + "~" + letters
	if wake != "" {
		id += "~" + wake
	}
	return id
}

// UserHash is B's user ID as a seat's ID names who wakes it.
func UserHash(user string) string {
	sum := sha256.Sum256([]byte(user))
	return "u" + hex.EncodeToString(sum[:4])
}

// wakes: what user said (a person: not an agent's words) wakes the seat with wake.
func wakes(wake, user, kind string) bool {
	if kind != "" && kind != "user" {
		return false
	}
	return wake == "all" || (wake != "" && wake == UserHash(user))
}
