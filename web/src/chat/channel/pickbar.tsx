// Messages picked (kumo, 2026-12-01: 多选转发; 2026-12-03: 复制转发, the joystick): in the
// composer's place while picking, the composer's shell holding how many are picked and its keys in
// the menu items' style. 复制 puts them on the clipboard as a forward (chat/fwdclip.ts), pasted in
// any composer as one piece; no 转发 of its own (kumo, 2026-12-03: 只保留复制和取消). At the right,
// the joystick of 选择文字 (chat/joystick.tsx), a step a whole message: the end chosen moves on,
// the messages it passes picked or put back (pickrange.ts). Esc, or 取消, stops picking.
import { Copy } from "lucide-react";
import { useEffect, useRef } from "react";
import { t } from "../../i18n";
import { cn, MENU_ITEM, SHELL, SHELL_LINE } from "../../ui";
import { Joystick, LAYER, paneOf, type End } from "../joystick";

type Props = {
  n: number;
  /** The conversation's scroller (the joystick's); none yet, no joystick. */
  scroller: HTMLElement | null;
  /** The heights in the window of the two ends' messages (none: not drawn). */
  at: () => { start?: number; end?: number };
  /** An end moved a message up (-1) or down (1): which moved (the other, where that one would
   *  have passed it), none: nothing. */
  step: (end: End, by: -1 | 1) => End | undefined | void;
  /** What is picked: as it changes, the joystick's arrows are placed again. */
  version: unknown;
  copy: () => void;
  done: () => void;
};

export function PickBar({ n, scroller, at, step, version, copy, done }: Props) {
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && (e.preventDefault(), done());
    addEventListener("keydown", esc);
    return () => removeEventListener("keydown", esc);
  }, [done]);
  // Pressing a key of the bar takes no focus.
  const still = (e: React.SyntheticEvent) => e.preventDefault();
  return (
    <div ref={bar} {...{ [LAYER]: "" }} onMouseDown={still} className={cn(SHELL, SHELL_LINE, "flex items-center gap-1 p-2 select-none")}>
      <span className="min-w-0 flex-1 truncate px-2.5 text-sm text-ink-2 tabular-nums">{t("msg.picked", { n })}</span>
      <button type="button" onClick={copy} disabled={!n} data-disabled={!n || undefined} className={cn(MENU_ITEM, "w-fit")}>
        <span className="text-ink-2">
          <Copy size={15} />
        </span>
        {t("msg.copy")}
      </button>
      <button type="button" onClick={done} className={cn(MENU_ITEM, "w-fit")}>
        {t("me.cancel")}
      </button>
      {scroller && <Joystick scroller={scroller} pane={() => paneOf(scroller, bar.current)} at={at} step={step} version={version} />}
    </div>
  );
}
