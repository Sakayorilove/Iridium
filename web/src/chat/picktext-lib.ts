// The sums of 选择文字 (picktext.tsx, joystick.tsx; kumo, 2026-12-03), apart from the page for
// tests: what the pieces of text the page measures make as lines, which line is at a height, how
// fast the joystick pushed steps an end, the keys, and what is copied of several messages.

/** A piece of a line as the page measures it (a text node's rect on one line), its ends what
 *  the caller keeps with it. */
export type Piece<P> = { top: number; bottom: number; left: number; right: number; at: P };
/** A line: its box, and its first and last piece's ends (where it starts, where it ends). */
export type Line<P> = { top: number; bottom: number; left: number; right: number; first: P; last: P };

/** Pieces in the order of the text, made lines: one goes on the line before it when the two are
 *  side by side (they share more than half the shorter one's height), else starts a new one; a
 *  line's first and last are its first and last pieces in that order. Empty pieces (no height or
 *  no width) are none. */
export function mergeLines<P>(pieces: Piece<P>[]): Line<P>[] {
  const lines: Line<P>[] = [];
  for (const p of pieces) {
    if (p.bottom - p.top <= 0 || p.right - p.left <= 0) continue;
    const l = lines.at(-1);
    const shared = l ? Math.min(l.bottom, p.bottom) - Math.max(l.top, p.top) : 0;
    if (l && shared > Math.min(l.bottom - l.top, p.bottom - p.top) / 2) {
      l.top = Math.min(l.top, p.top);
      l.bottom = Math.max(l.bottom, p.bottom);
      l.left = Math.min(l.left, p.left);
      l.right = Math.max(l.right, p.right);
      l.last = p.at;
    } else lines.push({ top: p.top, bottom: p.bottom, left: p.left, right: p.right, first: p.at, last: p.at });
  }
  return lines;
}

/** The line at height y: the one it is in, else the nearest (lines from top to bottom); none
 *  with no lines. */
export function lineAt<L extends { top: number; bottom: number }>(lines: L[], y: number): L | undefined {
  let best: L | undefined;
  let far = Infinity;
  for (const l of lines) {
    const d = y < l.top ? l.top - y : y > l.bottom ? y - l.bottom : 0;
    if (d < far) (best = l), (far = d);
    if (d === 0) break;
  }
  return best;
}

/** What 复制 copies of the parts of messages picked: one message's words as they are; several,
 *  each under its speaker's name (said: "name：words"), a blank line between them. Parts with no
 *  words are none; one with no name, its words alone. */
export function joinParts(parts: { who: string; text: string }[], said: (who: string, text: string) => string): string {
  const got = parts.map((p) => ({ who: p.who, text: p.text.replace(/^\n+|\s+$/g, "") })).filter((p) => p.text);
  if (got.length === 1) return got[0]!.text;
  return got.map((p) => (p.who ? said(p.who, p.text) : p.text)).join("\n\n");
}

/** Whether a message's menu has 选择文字: a finger pressed last, or the phone's layout (a
 *  computer's mouse picks words as it always has). */
export const offerPickText = (touched: boolean, phone: boolean) => touched || phone;

/** The waits of a held ↑ or ↓ (joystick.tsx), the i-th before the step after it: 300 ms first,
 *  each 0.8 of the one before, down to 60 ms. */
export const repeatWait = (i: number) => Math.max(60, Math.round(300 * 0.8 ** i));

/** A key held: a step at once, then one after each wait (repeatWait) till let go (what it
 *  gives). */
export function repeat(step: () => void): () => void {
  let i = 0;
  let h: ReturnType<typeof setTimeout> | undefined;
  const next = () => void (h = setTimeout(() => (step(), next()), repeatWait(i++)));
  step();
  next();
  return () => clearTimeout(h);
}

/** How far to scroll (px, down more than 0) to bring an end at height y into the pane, margin
 *  inside its edges; 0 where it is in. */
export const intoPane = (y: number, top: number, bottom: number, margin: number) => (y < top + margin ? y - (top + margin) : y > bottom - margin ? y - (bottom - margin) : 0);

/** The line a step from line i goes to (by: -1 up, 1 down), if there is one and ok takes it (the
 *  start kept before the end). */
export function stepLine<L>(lines: L[], i: number, by: -1 | 1, ok: (l: L) => boolean): L | undefined {
  const l = i < 0 ? undefined : lines[i + by];
  return l && ok(l) ? l : undefined;
}

/** A key while picking (joystick.tsx): ↑ or ↓ alone a step of the end chosen (-1 up, 1 down),
 *  Tab (Shift+Tab too) the other end chosen, else nothing (0); none in a field typed in. */
export function keyOf(e: { key: string; ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey: boolean }, typing: boolean): -1 | 1 | "swap" | 0 {
  if (typing || e.ctrlKey || e.metaKey || e.altKey) return 0;
  if (e.key === "Tab") return "swap";
  if (e.shiftKey) return 0;
  return e.key === "ArrowUp" ? -1 : e.key === "ArrowDown" ? 1 : 0;
}

/** How far the joystick goes from its centre, px. */
export const REACH = 28;
/** How fast an end moves with the joystick pushed dy px (up less than 0), held pushed for ms,
 *  steps a second, signed: none within a fifth of its reach (a finger's tremble); from 1.5 a second
 *  at first, growing as it is held (doubling about every 0.7 s), up to what how far it is pushed
 *  allows (6 a second just past the fifth, 30 at its full reach): slow first, faster the longer
 *  (kumo, 2026-12-03: it went fast at once). */
export function pushRate(dy: number, ms = Infinity, reach = REACH): number {
  const f = Math.min(1, Math.abs(dy) / reach);
  if (f < 0.2) return 0;
  const cap = 6 + 24 * ((f - 0.2) / 0.8) ** 2;
  const ramp = 1.5 * 2 ** (Math.max(0, ms) / 700);
  return Math.sign(dy) * Math.min(cap, ramp);
}

/** The steps due in dt ms at rate steps a second, carry what was left over from before: how many
 *  (at most 8 a frame), and what is left over now. Pushed from rest, carry 1: a step at once. */
export function stepsDue(carry: number, rate: number, dt: number): { n: number; carry: number } {
  const due = carry + (Math.abs(rate) * Math.min(dt, 100)) / 1000;
  const n = Math.min(8, Math.floor(due));
  return { n, carry: n === 8 ? 0 : due - n };
}

/** A press on the joystick that never went past this many px: a tap (the other end chosen). */
export const TAP = 6;
