// Something with a menu of its own at a right click or a long press (a reply, a file): 引用 where
// it may be answered (a channel's message), 复制; 折叠 or 展开 on a message that folds
// (foldstate.ts FoldMenu). A right click on words chosen keeps the browser's menu (chosen before
// the press: WebKit chooses the word under the pointer as it goes down). A message of a
// channel (act) has more (react.tsx, which the chat loads and puts in acts; a public link's page
// has none of it): the emoji to react with at the top, 撤回 at the foot, its reactions under it.
import { Menu } from "@base-ui/react/menu";
import { Copy, FoldVertical, ListChecks, PencilLine, Reply, UnfoldVertical } from "lucide-react";
import { createContext, useContext, useRef, useState, type ComponentType, type ReactNode } from "react";
import { FoldMenu } from "./foldstate";
import { t } from "../i18n";
import { toast } from "../toast";
import { cn, own, useEver, useLongPress, usePointAnchor, MenuPortal, MENU_ITEM } from "../ui";
import type { Act } from "./react";

/** What a channel's message has besides, once react.tsx is loaded. */
export const acts: { Top?: ComponentType<{ act: Act }>; Foot?: ComponentType<{ act: Act }>; Under?: ComponentType<{ act: Act }> } = {};

const ITEM =
  MENU_ITEM;

/** Messages picked to forward (kumo, 2026-12-01: 多选转发; chat/channel/page.tsx): on, a press on
 *  a channel's message picks it or puts it back, drawn as a picked row is (g-picked), its own
 *  keys and menu not pressed; start, from a message's menu (多选), it the first picked. */
export type Pick = { on: boolean; has: (n: number) => boolean; toggle: (n: number) => void; start: (n: number) => void };
export const Picking = createContext<Pick | null>(null);

/** children with 复制 (copy) in a menu of their own, and 引用 (quote) first given quote; with
 *  nothing to copy, children alone. */
export function Copyable({ copy, children, className, quote, edit, act }: { copy?: string; children: ReactNode; className?: string; quote?: () => void; edit?: () => void; act?: Act }) {
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const down = useRef({ x: 0, y: 0 });
  // Words chosen before the right button went down: WebKit (Safari, the desktop app on a Mac)
  // chooses the word under it first, and that one is no choice of the user's.
  const chose = useRef(false);
  const pickOn = useRef(false);
  const lp = useLongPress(() => pickOn.current || setAt(down.current));
  const fold = useContext(FoldMenu);
  const pick = useContext(Picking);
  const ever = useEver(at !== null);
  if (copy === undefined) return <div className={className}>{children}</div>;
  const anchor = usePointAnchor(at);
  const seq = act?.seq;
  const picking = !!pick?.on && seq !== undefined;
  pickOn.current = picking;
  return (
    <div
      // Picking: the whole message a key, its padding over its margin so nothing moves.
      className={cn(className, picking && "-m-1.5 cursor-pointer rounded-lg p-1.5 select-none", picking && pick.has(seq) && "g-picked")}
      {...lp}
      onClickCapture={(e) => {
        lp.onClickCapture(e);
        if (picking && !e.defaultPrevented) (e.preventDefault(), e.stopPropagation(), pick.toggle(seq));
      }}
      onPointerDown={(e) => {
        down.current = { x: e.clientX, y: e.clientY };
        if (e.button === 2 || e.ctrlKey) chose.current = !!getSelection()?.toString();
        lp.onPointerDown(e);
      }}
      onContextMenu={(e) => {
        lp.onContextMenu(e);
        // Picking: no menu, a press is all it takes.
        if (picking) return void e.preventDefault();
        if (e.defaultPrevented || !own(e) || (chose.current && getSelection()?.toString())) return;
        e.preventDefault();
        if (!chose.current) getSelection()?.removeAllRanges();
        setAt({ x: e.clientX, y: e.clientY });
      }}
    >
      <FoldMenu.Provider value={null}>{children}</FoldMenu.Provider>
      {act && acts.Under && <acts.Under act={act} />}
      {ever && <Menu.Root open={at !== null} onOpenChange={(o) => !o && setAt(null)}>
        <MenuPortal>
          <Menu.Positioner anchor={anchor} side="bottom" align="start" sideOffset={4} collisionPadding={8} className="z-50">
            <Menu.Popup finalFocus={false} className="g-unfold glass thick float min-w-48 rounded-lg p-1.5 text-ink outline-none">
              {quote && (
                <Menu.Item onClick={quote} className={ITEM}>
                  <span className="text-ink-2">
                    <Reply size={15} />
                  </span>
                  {t("msg.quote")}
                </Menu.Item>
              )}
              {/* One's own words, said: changed for everyone (kumo, 2026-12-01). */}
              {edit && (
                <Menu.Item onClick={edit} className={ITEM}>
                  <span className="text-ink-2">
                    <PencilLine size={15} />
                  </span>
                  {t("msg.edit")}
                </Menu.Item>
              )}
              {pick && seq !== undefined && !pick.on && (
                <Menu.Item onClick={() => pick.start(seq)} className={ITEM}>
                  <span className="text-ink-2">
                    <ListChecks size={15} />
                  </span>
                  {t("msg.pick")}
                </Menu.Item>
              )}
              <Menu.Item onClick={() => void navigator.clipboard.writeText(copy).then(() => toast(t("msg.copied")))} className={ITEM}>
                <span className="text-ink-2">
                  <Copy size={15} />
                </span>
                {t("msg.copy")}
              </Menu.Item>
              {fold && (
                <Menu.Item onClick={() => fold.set(!fold.folded)} className={ITEM}>
                  <span className="text-ink-2">{fold.folded ? <UnfoldVertical size={15} /> : <FoldVertical size={15} />}</span>
                  {t(fold.folded ? "menu.unfold" : "msg.fold")}
                </Menu.Item>
              )}
              {act && acts.Foot && <acts.Foot act={act} />}
              {act && acts.Top && <acts.Top act={act} />}
            </Menu.Popup>
          </Menu.Positioner>
        </MenuPortal>
      </Menu.Root>}
    </div>
  );
}
