// The joystick (kumo, 2026-12-03, 选择文字: picktext.tsx): while picking, the send key's place holds
// a stick. Pressed and pushed up or down, the end chosen moves on, a step at a time, as fast as it
// is pushed (picktext-lib.ts pushRate: pushed a little, a line now and then; all the way, fast),
// the conversation scrolled to keep that end in view; let go, it springs back to its centre and
// stops. Tapped (not pushed), a step: up on its upper half, down on its lower. With a keyboard, ↑/↓
// step the end chosen (held, again and again, faster: repeat; the page not scrolled by them), Tab
// chooses the other. An end off the pane shows as a small arrow at the conversation's top or foot;
// pressed, it is scrolled into view and chosen.
//
// What an end and a step are is the caller's (a text selection's end and a line; a range of
// messages' end and a message): it says the heights of its ends (at) and moves one (step).
import { ArrowDown, ArrowUp } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { t } from "../i18n";
import { cn } from "../ui";
import { intoPane, keyOf, pushRate, REACH, repeat, stepsDue, TAP } from "./picktext-lib";
import { moveDown } from "./stick";

export type End = "start" | "end";

/** The part of a conversation (its scroller) one sees: under its top padding (the head floats
 *  over it), over the top of what floats at its foot (foot: the bar while picking). */
export function paneOf(scroller: HTMLElement, foot?: Element | null): { top: number; bottom: number } {
  const r = scroller.getBoundingClientRect();
  const pad = parseFloat(getComputedStyle(scroller).paddingTop) || 0;
  return { top: r.top + pad, bottom: Math.min(r.bottom, foot?.getBoundingClientRect().top ?? Infinity) };
}

/** Marks what floats while picking (the bar, the arrows): a press on it is not a press outside. */
export const LAYER = "data-pick-layer";

const MARK = { start: "pick.startMark", end: "pick.endMark" } as const;

export type JoystickProps = {
  /** The conversation's scroller (a Stick's: scrolled through it, stick.tsx moveDown). */
  scroller: HTMLElement;
  /** The pane, in the window's coordinates (paneOf). */
  pane: () => { top: number; bottom: number };
  /** The heights in the window of the two ends (none: not on the page). */
  at: () => { start?: number; end?: number };
  /** An end moved one step up (-1) or down (1): a line, a message. Which end moved (the other,
   *  when that one would have passed it), none: nothing moved. */
  step: (end: End, by: -1 | 1) => End | undefined | void;
  /** What the ends are: as it changes, the arrows are placed again. */
  version: unknown;
};

export function Joystick(props: JoystickProps) {
  const p = useRef(props);
  p.current = props;
  const [chosen, setChosen] = useState<End>("end");
  const chosenRef = useRef(chosen);
  chosenRef.current = chosen;
  // How far it is pushed (px, down more than 0); held: the finger's, where it went down, the
  // farthest it went, the steps' carry.
  const [dy, setDy] = useState(0);
  const hold = useRef<{ id: number; y0: number; dy: number; far: number; carry: number; last: number; since: number } | null>(null);
  const keyStop = useRef<(() => void) | null>(null);
  // The ends off the pane: above (-1) or below (1), and the pane.
  const [off, setOff] = useState<{ start?: -1 | 1; end?: -1 | 1; top: number; bottom: number }>({ top: 0, bottom: 0 });
  const frame = useRef(0);

  const place = () => {
    const { pane, at } = p.current;
    const b = pane();
    const a = at();
    const side = (y?: number) => (y === undefined ? undefined : y < b.top ? -1 : y > b.bottom ? 1 : undefined);
    const s = side(a.start);
    const e = side(a.end);
    setOff({ ...(s ? { start: s } : {}), ...(e ? { end: e } : {}), top: b.top, bottom: b.bottom });
  };
  const soon = () => {
    if (frame.current) return;
    frame.current = requestAnimationFrame(() => ((frame.current = 0), place()));
  };
  /** An end in view: scrolled to, a margin inside the pane. */
  const show = (end: End) => {
    const { pane, at, scroller } = p.current;
    const y = at()[end];
    const b = pane();
    const d = y === undefined ? 0 : intoPane(y, b.top, b.bottom, 48);
    if (d) moveDown(scroller, -d);
  };
  const step = (end: End, by: -1 | 1) => {
    const moved = p.current.step(end, by) || end;
    if (moved !== chosenRef.current) ((chosenRef.current = moved), setChosen(moved));
    show(moved);
    soon();
  };
  useLayoutEffect(place, [props.version]);
  useEffect(() => {
    const el = props.scroller;
    let arrow: string | null = null;
    const stop = () => ((arrow = null), keyStop.current?.(), (keyStop.current = null));
    const key = (e: KeyboardEvent) => {
      const typing = e.target instanceof Element && !!e.target.closest("input, textarea, select, [contenteditable]");
      const k = keyOf(e, typing);
      if (!k) return;
      e.preventDefault();
      if (k === "swap") return void setChosen((c) => (c === "start" ? "end" : "start"));
      if (e.repeat && arrow === e.key) return;
      stop();
      arrow = e.key;
      keyStop.current = repeat(() => step(chosenRef.current, k));
    };
    const up = (e: KeyboardEvent) => void (e.key === arrow && stop());
    el.addEventListener("scroll", soon, { passive: true });
    addEventListener("resize", soon);
    addEventListener("keydown", key);
    addEventListener("keyup", up);
    addEventListener("blur", stop);
    return () => {
      el.removeEventListener("scroll", soon);
      removeEventListener("resize", soon);
      removeEventListener("keydown", key);
      removeEventListener("keyup", up);
      removeEventListener("blur", stop);
      cancelAnimationFrame(frame.current);
      frame.current = 0;
      stop();
      hold.current = null;
    };
  }, [props.scroller]);

  // While held: each frame, the steps due at how far it is pushed.
  const run = (now: number) => {
    const h = hold.current;
    if (!h) return;
    if (!pushRate(h.dy)) h.since = now;
    const rate = pushRate(h.dy, now - h.since);
    if (!rate) h.carry = 1;
    else {
      const due = stepsDue(h.carry, rate, now - h.last);
      h.carry = due.carry;
      for (let i = 0; i < due.n; i++) step(chosenRef.current, rate < 0 ? -1 : 1);
    }
    h.last = now;
    requestAnimationFrame(run);
  };
  // Tapped (not pushed): a step up on its upper half, down on its lower (kumo, 2026-12-03).
  const letGo = (e: React.PointerEvent, tap: boolean) => {
    const h = hold.current;
    if (h?.id !== e.pointerId) return;
    hold.current = null;
    setDy(0);
    if (!tap || h.far >= TAP) return;
    const r = e.currentTarget.getBoundingClientRect();
    step(chosenRef.current, h.y0 < r.top + r.height / 2 ? -1 : 1);
  };

  const mark = t(MARK[chosen]);
  return (
    <>
      <button
        type="button"
        aria-label={`${t("pick.stick")} · ${mark}`}
        onPointerDown={(e) => {
          e.preventDefault();
          e.currentTarget.setPointerCapture?.(e.pointerId);
          hold.current = { id: e.pointerId, y0: e.clientY, dy: 0, far: 0, carry: 1, last: performance.now(), since: performance.now() };
          requestAnimationFrame(run);
        }}
        onPointerMove={(e) => {
          const h = hold.current;
          if (h?.id !== e.pointerId) return;
          h.dy = Math.max(-REACH, Math.min(REACH, e.clientY - h.y0));
          h.far = Math.max(h.far, Math.abs(e.clientY - h.y0));
          setDy(h.dy);
        }}
        onPointerUp={(e) => letGo(e, true)}
        onPointerCancel={(e) => letGo(e, false)}
        onContextMenu={(e) => e.preventDefault()}
        className="grid size-8 shrink-0 touch-none place-items-center select-none [-webkit-touch-callout:none] pointer-coarse:size-10"
      >
        {/* A stick, as a game's (kumo, 2026-12-03: no words on it): a round well, a knob in it
            pushed with the finger, springing back as let go; nothing else on it, no words, dot or
            arrow (kumo, 2026-12-03, said again). A tap on its upper or lower half still steps. */}
        <span className="relative grid size-8 place-items-center rounded-full bg-fill shadow-[inset_0_0_0_0.5px_var(--edge)] pointer-coarse:size-10">
          <span
            style={{ translate: `0 ${(dy / REACH) * 7}px` }}
            className={cn("size-4.5 rounded-full bg-ink shadow-[0_1px_3px_oklch(0_0_0/0.3)] pointer-coarse:size-5.5", !dy && "transition-[translate] duration-(--dur-2) ease-(--ease-spring)")}
          />
        </span>
      </button>
      {createPortal(
        <>
          {([-1, 1] as const).map((side) => {
            const ends = (["start", "end"] as const).filter((end) => off[end] === side);
            if (!ends.length) return null;
            return (
              <div key={side} {...{ [LAYER]: "" }} style={{ top: side < 0 ? off.top + 6 : off.bottom - 30 }} className="fixed right-[max(12px,env(safe-area-inset-right))] z-40 flex gap-1">
                {ends.map((end) => (
                  <button key={end} type="button" onClick={() => (setChosen(end), show(end))} className={cn("g-fade glass float flex h-6 items-center gap-0.5 rounded-full px-2 text-xs", end === chosen ? "text-ink" : "text-ink-3")}>
                    {side < 0 ? <ArrowUp size={12} /> : <ArrowDown size={12} />}
                    {t(MARK[end])}
                  </button>
                ))}
              </div>
            );
          })}
        </>,
        document.body,
      )}
    </>
  );
}
