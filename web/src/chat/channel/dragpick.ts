// Messages picked by a drag (kumo, 2026-12-03): a mouse's drag in a channel's conversation that
// starts on blank (beside or between messages, not on words, nor a key, a link, a picture, code)
// picks messages, not words: 多选 is on from the message under its start, every message the pointer
// passes joins the range from it (dragged back, those left go again), the conversation scrolled
// near its top or foot; let go, the range stays picked, the pick bar under it (pickbar.tsx). One
// that starts on words is the browser's choosing of words, as ever; a press that does not move
// picks nothing (a double click there answers, copyable.tsx). A finger's drag scrolls, as ever.
import { onWords } from "../../ui";
import { NOT_BESIDE } from "../reply-lib";
import { moveDown } from "../stick";
import type { Ends } from "./pickrange";

/** What marks a message that may be picked, with its number (copyable.tsx). */
export const PICK_SEQ = "data-pick-seq";

/** Whether a press starts a drag that picks messages: a mouse's (or a pen's) main button, on blank
 *  (onBlank), not on words. */
export const startsPick = (e: { button: number; pointerType: string }, blank: boolean) => e.button === 0 && e.pointerType !== "touch" && blank;

/** The message at height y, of those drawn (their numbers and heights, top to bottom): the one
 *  it is in, else the nearest. */
export function seqAt(msgs: readonly { seq: number; top: number; bottom: number }[], y: number): number | undefined {
  let best: number | undefined;
  let far = Infinity;
  for (const m of msgs) {
    const d = y < m.top ? m.top - y : y > m.bottom ? y - m.bottom : 0;
    if (d < far) (best = m.seq), (far = d);
  }
  return best;
}

/** The message a press at height y on blank is by: the one whose words begin just under it (its
 *  head is above them), else the one it is in or nearest. */
export function headAt(msgs: readonly { seq: number; top: number; bottom: number }[], y: number): number | undefined {
  const under = msgs.find((m) => m.top >= y && m.top - y <= 44);
  return under ? under.seq : seqAt(msgs, y);
}

/** What is picked with the drag from message anchor now over message over (order: the numbers of
 *  those that may be picked, in order): those picked before it (base) and all from the one to the
 *  other; its ends, the range's. None if either is not one of order. */
export function dragRange(order: readonly number[], base: ReadonlySet<number>, anchor: number, over: number): { picked: Set<number>; ends: Ends } | null {
  const a = order.indexOf(anchor);
  const b = order.indexOf(over);
  if (a < 0 || b < 0) return null;
  const [i, j] = a <= b ? [a, b] : [b, a];
  const picked = new Set(base);
  for (let k = i; k <= j; k++) picked.add(order[k]!);
  return { picked, ends: { start: order[i]!, end: order[j]! } };
}

/** Whether a press at (x, y) on target is on blank: not on a key and the like (NOT_BESIDE), nor on
 *  a letter of words that may be chosen (ui.tsx onWords). */
export function onBlank(target: Element, x: number, y: number): boolean {
  return !target.closest(NOT_BESIDE) && !onWords(target, x, y);
}

/** The messages drawn in scroller that may be picked, their numbers and heights. */
const drawn = (scroller: HTMLElement) =>
  [...scroller.querySelectorAll<HTMLElement>(`[${PICK_SEQ}]`)].map((el) => {
    const r = el.getBoundingClientRect();
    return { seq: Number(el.getAttribute(PICK_SEQ)), top: r.top, bottom: r.bottom };
  });

/** The edge band near the pane's top or foot the conversation scrolls in, px; how fast at most, px a ms. */
const BAND = 48;
const FAST = 1.2;

type Opts = {
  /** Whether messages may be picked here now (one of the channel's people). */
  may: () => boolean;
  /** The numbers of those that may be picked, in order. */
  order: () => readonly number[];
  /** What is picked now (none: not picking). */
  picked: () => ReadonlySet<number> | null;
  set: (picked: Set<number>, ends: Ends) => void;
  /** While picking, a press on blank by a message (its head, beside it) picks it or puts it back. */
  toggle?: (seq: number) => void;
  /** The part of the conversation seen (joystick.tsx paneOf). */
  pane: () => { top: number; bottom: number };
};

/** A drag on blank in scroller picks messages (above). Gives what stops it listening. */
export function dragPick(scroller: HTMLElement, o: Opts): () => void {
  // in: the press began in a message's own box (copyable.tsx), whose press picks it or puts it back.
  let drag: { id: number; x: number; y: number; at: { x: number; y: number }; anchor?: number; base: ReadonlySet<number>; frame: number; last: number; in: boolean } | null = null;
  const update = () => {
    const d = drag;
    if (!d || d.anchor === undefined) return;
    const over = seqAt(drawn(scroller), d.at.y);
    const r = over !== undefined ? dragRange(o.order(), d.base, d.anchor, over) : null;
    if (r) o.set(r.picked, r.ends);
  };
  // Near the pane's top or foot, the conversation scrolls, faster the nearer the edge; the
  // message under the pointer taken again as it does.
  const tick = (now: number) => {
    const d = drag;
    if (!d) return;
    const b = o.pane();
    const depth = d.at.y < b.top + BAND ? -Math.min(1, (b.top + BAND - d.at.y) / BAND) : d.at.y > b.bottom - BAND ? Math.min(1, (d.at.y - b.bottom + BAND) / BAND) : 0;
    const dt = Math.min(32, now - (d.last || now));
    d.last = now;
    if (depth && d.anchor !== undefined) {
      moveDown(scroller, Math.sign(depth) * FAST * depth * depth * dt);
      update();
    }
    d.frame = requestAnimationFrame(tick);
  };
  const down = (e: PointerEvent) => {
    const el = e.target instanceof Element ? e.target : null;
    // Not on its scrollbar.
    if (!el || !o.may() || e.clientX - scroller.getBoundingClientRect().left >= scroller.clientWidth) return;
    // A finger's drag scrolls: not looked at further.
    if (e.pointerType === "touch" || !startsPick(e, onBlank(el, e.clientX, e.clientY))) return;
    drag = { id: e.pointerId, x: e.clientX, y: e.clientY, at: { x: e.clientX, y: e.clientY }, base: new Set(), frame: 0, last: 0, in: !!el.closest(`[${PICK_SEQ}]`) };
  };
  // On blank, the browser chooses no words from the press; what was chosen goes, as a press there
  // takes it away.
  const mouse = (e: MouseEvent) => {
    if (!drag || e.button !== 0) return;
    e.preventDefault();
    if (e.detail < 2) getSelection()?.removeAllRanges();
  };
  const move = (e: PointerEvent) => {
    const d = drag;
    if (d?.id !== e.pointerId) return;
    d.at = { x: e.clientX, y: e.clientY };
    if (d.anchor === undefined) {
      if (Math.hypot(e.clientX - d.x, e.clientY - d.y) < 6) return;
      const anchor = seqAt(drawn(scroller), d.y);
      if (anchor === undefined || !o.order().includes(anchor)) return void (drag = null);
      d.anchor = anchor;
      d.base = o.picked() ?? new Set();
      getSelection()?.removeAllRanges();
      d.frame = requestAnimationFrame(tick);
    }
    update();
  };
  const up = (e: PointerEvent) => {
    const d = drag;
    if (d?.id !== e.pointerId) return;
    drag = null;
    cancelAnimationFrame(d.frame);
    // A press, no drag, on blank while picking: the message it is by (its head above its words
    // too) picked or put back (kumo, 2026-12-03).
    // In a message's own box, its press does it (picked twice, it was put back: kumo, 2026-12-03,
    // a blank beside a bubble pressed in vain).
    if (d.anchor === undefined) {
      if (d.in) return;
      const seq = o.picked() ? headAt(drawn(scroller), d.y) : undefined;
      if (seq !== undefined && o.order().includes(seq)) o.toggle?.(seq);
      return;
    }
    // A drag let go over a message is no press on it (picking, a press picks or puts back).
    const eat = (c: MouseEvent) => (c.preventDefault(), c.stopPropagation(), removeEventListener("click", eat, true));
    addEventListener("click", eat, true);
    setTimeout(() => removeEventListener("click", eat, true), 300);
  };
  scroller.addEventListener("pointerdown", down);
  scroller.addEventListener("mousedown", mouse);
  addEventListener("pointermove", move);
  addEventListener("pointerup", up);
  addEventListener("pointercancel", up);
  return () => {
    if (drag) cancelAnimationFrame(drag.frame);
    drag = null;
    scroller.removeEventListener("pointerdown", down);
    scroller.removeEventListener("mousedown", mouse);
    removeEventListener("pointermove", move);
    removeEventListener("pointerup", up);
    removeEventListener("pointercancel", up);
  };
}
