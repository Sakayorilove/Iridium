// The centered window shared by the file previews (chat/files.tsx), the file browser, the usage,
// 管理, a forward, a session's record and a terminal: one backdrop, centering and unfold animation.
//
// No window has a close key (kumo, 2026-12-06: as the file browser never had one): a press beside
// it (the backdrop, Base UI's; never less than 3% of the screen at each side) shuts it, the back
// gesture as before, Esc where the window lets it. In the phone's layout (ui.tsx PHONE) the blank
// over it is a band of its own: pressed, one step back (a detail's to its list, useWindowBack),
// or, with no step to take, shut.
import { Dialog } from "@base-ui/react/dialog";
import { createContext, useContext, useEffect, useRef, useState, type KeyboardEventHandler, type ReactNode } from "react";
import { t } from "./i18n";
import { cn, DialogPortal, PHONE, useMedia } from "./ui";

/** The band's way back, set from inside the window; none, the band shuts it. */
const WindowBack = createContext<((back: { run: () => void } | null) => void) | null>(null);

/** A window's one step back (管理's detail to its list, a forward inside a forward to the one it
 *  is in), taken by the band over it in the phone's layout; undefined, no step: the band shuts. */
export function useWindowBack(run: (() => void) | undefined) {
  const set = useContext(WindowBack);
  const at = useRef(run);
  at.current = run;
  const has = !!run;
  useEffect(() => {
    if (!set || !has) return;
    set({ run: () => at.current?.() });
    return () => set(null);
  }, [set, has]);
}

/** Centered dialog shell for a file preview, the file browser and the windows like it; callers set
 *  height and layout. Its box (rounded, clipping) inside the popup, so the band can stand over it. */
export function FileWindow({ className, children, onKeyDown }: { className?: string; children: ReactNode; onKeyDown?: KeyboardEventHandler<HTMLDivElement> }) {
  const phone = useMedia(PHONE);
  const [back, setBack] = useState<{ run: () => void } | null>(null);
  // From the top of the screen down to the window's top edge, across the screen; transparent.
  const band = "absolute bottom-full left-1/2 h-[50dvh] w-screen -translate-x-1/2 cursor-default outline-none";
  return (
    <DialogPortal>
      <Dialog.Backdrop data-window-shade="" className="fixed inset-0 z-50 bg-paper/70 backdrop-blur-sm transition-opacity duration-(--dur-2) data-ending-style:opacity-0 data-starting-style:opacity-0" />
      <Dialog.Popup onKeyDown={onKeyDown} className={cn("g-unfold fixed top-1/2 left-1/2 z-50 flex w-[min(960px,94vw)] -translate-x-1/2 -translate-y-1/2 flex-col text-ink outline-none", className)}>
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl bg-paper shadow-(--shadow-float)">
          <WindowBack.Provider value={setBack}>{children}</WindowBack.Provider>
        </div>
        {/* Last, so the window's own first key, not this, is focused as it opens. A click, not a
            press: one begun in the window (a scroll, a drag) and let go here is no click on it. */}
        {phone && (back ? <button type="button" data-window-top="" aria-label={t("nav.back")} onClick={back.run} className={band} /> : <Dialog.Close data-window-top="" aria-label={t("nav.close")} className={band} />)}
      </Dialog.Popup>
    </DialogPortal>
  );
}
