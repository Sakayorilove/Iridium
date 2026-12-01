// Messages picked to forward (kumo, 2026-12-01: 多选转发): in the composer's place while picking,
// the composer's shell holding how many are picked and two keys in the menu items' style; 转发
// opens the sessions to send them to, the search's own rows (jump.tsx Jump), and sends them there
// as one merged forward (forward.ts forwardContent), the form a channel keeps and draws as its
// card. Esc, or 取消, stops picking.
import { Popover } from "@base-ui/react/popover";
import { Forward } from "lucide-react";
import { Suspense, useEffect, useRef, useState } from "react";
import type { Session } from "../../api/types.gen";
import { t } from "../../i18n";
import { lazyAhead, useAhead } from "../../prefetch";
import { cn, MENU_ITEM, PopSurface, SHELL, SHELL_LINE } from "../../ui";

/** The search's rows, its code fetched once the bar is idle and as 转发 is pointed at or pressed. */
const Jump = lazyAhead(() => import("../../jump").then((m) => m.Jump));

export function PickBar({ n, channel, chatCode, forward, done }: { n: number; channel: string; chatCode: () => void; forward: (to: Session) => Promise<void>; done: () => void }) {
  const [open, setOpen] = useState(false);
  const key = useRef<HTMLButtonElement>(null);
  const ahead = useAhead(() => Jump.ahead(), []);
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && !open && (e.preventDefault(), done());
    addEventListener("keydown", esc);
    return () => removeEventListener("keydown", esc);
  }, [open, done]);
  return (
    <div className={cn(SHELL, SHELL_LINE, "flex items-center gap-1 p-2")}>
      <span className="min-w-0 flex-1 truncate px-2.5 text-sm text-ink-2 tabular-nums">{t("msg.picked", { n })}</span>
      <button type="button" onClick={done} className={cn(MENU_ITEM, "w-fit")}>
        {t("me.cancel")}
      </button>
      <Popover.Root open={open} onOpenChange={setOpen}>
        <Popover.Trigger
          render={
            <button ref={key} type="button" {...ahead} disabled={!n} className={cn(MENU_ITEM, "w-fit")} data-disabled={!n || undefined}>
              <span className="text-ink-2">
                <Forward size={15} />
              </span>
              {t("msg.forward")}
            </button>
          }
        />
        <PopSurface anchor={key.current} side="top" align="end" className="flex h-[min(420px,var(--available-height))] w-[min(360px,calc(100vw-16px))] flex-col pt-2">
          {open && (
            <Suspense>
              <Jump close={() => setOpen(false)} open={channel} chatCode={chatCode} onPick={(s) => (setOpen(false), void forward(s))} />
            </Suspense>
          )}
        </PopSurface>
      </Popover.Root>
    </div>
  );
}
