// 多选 by the joystick (kumo, 2026-12-03): while messages are picked, the composer's row is the
// pick bar and its right key the joystick of 选择文字 (chat/joystick.tsx), a step a whole message.
// What is picked has two ends, a range of the channel's messages between them: pushed, the end
// chosen moves on a message at a time, the one it comes to picked, the one it leaves put back; a
// press on a message still picks it or puts it back alone. Pure, for tests.
import { msgWords } from "../forward";
import type { Msg } from "./lib";

/** The two ends of what is picked, by the messages' numbers: start before end, or the same one. */
export type Ends = { start: number; end: number };

/** Whether a channel's message may be picked: one drawn with its menu (copyable.tsx, act), not
 *  Iridium's own lines, an error or an ask; an agent's only with words, files or a forward. */
export function pickable(m: Msg): boolean {
  if (m.author.kind === "iridium" || m.kind === "error" || m.kind === "ask") return false;
  if (m.author.kind !== "agent") return true;
  const w = msgWords(m);
  return !!w.words.trim() || m.files.length > 0 || w.forwards.length > 0;
}

/** A step of an end (by: -1 up, 1 down) over the messages that may be picked (order: their
 *  numbers, as drawn): moved out, the message it comes to is picked; moved in, the one it leaves is
 *  put back. One that would pass the other (both on one message) moves the other on instead, as
 *  选择文字's does (moved: the end that moved). None where it cannot move. */
export function stepPick(order: readonly number[], picked: ReadonlySet<number>, ends: Ends, which: "start" | "end", by: -1 | 1): { picked: Set<number>; ends: Ends; moved: "start" | "end" } | null {
  const s = order.indexOf(ends.start);
  const e = order.indexOf(ends.end);
  if (s < 0 || e < 0) return null;
  if (which === "start" && s + by > e) which = "end";
  else if (which === "end" && e + by < s) which = "start";
  const i = which === "start" ? s : e;
  const j = i + by;
  if (j < 0 || j >= order.length) return null;
  const out = which === "start" ? by < 0 : by > 0;
  const next = new Set(picked);
  if (out) next.add(order[j]!);
  else next.delete(order[i]!);
  return { picked: next, ends: which === "start" ? { start: order[j]!, end: ends.end } : { start: ends.start, end: order[j]! }, moved: which };
}
