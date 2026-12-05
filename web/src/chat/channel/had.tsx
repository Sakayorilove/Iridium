// 邀请 → 已有的会话 (kumo, 2026-12-06): a session this Iridium has, one in no channel among them
// (the sidebar draws no row for it: found here, by the jump box, or through 上下文), invited into
// the channel as a member: the members' POST with its id (docs/channels.md "邀请"). The list is
// the one carried (store.ts), there as the panel opens: nothing is asked for. Words typed narrow
// it; a press invites the session and the panel goes, as an agent added does (invite.tsx useAdd).
import { Menu } from "@base-ui/react/menu";
import { Ellipsis, LoaderCircle, Search } from "lucide-react";
import { useMemo, useState, type CSSProperties } from "react";
import type { Session, Workspace } from "../../api/types.gen";
import { useWorkspaces } from "../../data";
import { t, useLang } from "../../i18n";
import { MAKING } from "../../pending";
import { getCarried, useList } from "../../store";
import { standing } from "../../tree";
import { cn, fine, MENU_ITEM, tilde, titleOf } from "../../ui";
import { Face, faceSrc } from "./face";
import { useAdd, type Wake } from "./invite";

/** How many are drawn at a time; more as asked (还有 N 个). */
const STEP = 30;

/** The sessions that may be invited into channel: this Iridium's agents' (no channel, no
 *  subagent, none archived), those the list has (standing: not one in a group at another computer
 *  no one opened), not in it already; the latest first. */
export function invitable(list: Session[], ws: Workspace[] | undefined, channel: string): Session[] {
  const st = standing(list, ws);
  const hung = new Set([...st.hung.values()].flat().map((s) => s.id));
  return list
    .filter((s) => !s.channel && !s.subagent && !s.archived && !s.id.startsWith(MAKING) && !s.in?.includes(channel) && (st.rows.has(s.id) || hung.has(s.id) || !!s.in?.length))
    .sort((a, b) => b.updatedAt - a.updatedAt);
}

/** Whether s is one the words q (lower case, trimmed) name: its title or its folder. */
const named = (s: Session, q: string) => !q || titleOf(s).toLowerCase().includes(q) || s.cwd.toLowerCase().includes(q);

/** Their faces asked for ahead (the + pointed at, the page idle): drawn at once as the tab opens. */
export function facesAhead(ws: Workspace[] | undefined, channel: string) {
  for (const s of invitable(getCarried<Session[]>("list") ?? [], ws, channel).slice(0, STEP)) {
    const src = faceSrc(s.id, getCarried<Record<string, string>>("faces"), getCarried<number>("avatars") ?? 0);
    if (src) new Image().src = src;
  }
}

/** The tab's rows: the words at the top, then the sessions, each pressed invited. */
export function HadRows({ id, wake, done }: { id: string; wake: Wake; done?: () => void }) {
  useLang();
  const list = useList();
  const ws = useWorkspaces().data ?? undefined;
  const all = useMemo(() => invitable(list ?? [], ws, id), [list, ws, id]);
  const [typed, setTyped] = useState("");
  const [n, setN] = useState(STEP);
  const q = typed.trim().toLowerCase();
  const hits = useMemo(() => all.filter((s) => named(s, q)), [all, q]);
  const { busy, addSession } = useAdd(id, wake, done);
  const off = busy !== null;
  const shown = hits.slice(0, n);
  return (
    <>
      <label className="mb-1 flex h-8 shrink-0 items-center gap-2 rounded-md bg-fill px-2.5 text-ink-3 pointer-coarse:h-10">
        <Search size={14} className="shrink-0" />
        {/* Its keys its own: the menu's typeahead would take the letters; Esc and the arrows go on
            to the menu (shut, to the rows). */}
        <input
          value={typed}
          autoFocus={fine()}
          aria-label={t("nav.search")}
          onChange={(e) => (setTyped(e.target.value), setN(STEP))}
          onKeyDown={(e) => void (!["Escape", "ArrowDown", "ArrowUp", "Tab"].includes(e.key) && e.stopPropagation())}
          className="no-ring min-w-0 flex-1 bg-transparent text-sm text-ink"
        />
      </label>
      {/* Scrolled in itself, the words staying at the top. */}
      <div className="no-bar -mx-1.5 flex max-h-[min(352px,50svh)] flex-col overflow-y-auto px-1.5">
        {!shown.length && <div className="px-2.5 py-1.5 text-sm text-ink-3 select-none">{t("jump.none")}</div>}
        {shown.map((s, i) => (
          <Menu.Item key={s.id} closeOnClick={false} disabled={off} onClick={() => void addSession(s)} style={{ "--i": i } as CSSProperties} className={cn(MENU_ITEM, "data-disabled:opacity-40")}>
            {busy === `s:${s.id}` ? (
              <LoaderCircle size={16} className="shrink-0 animate-spin text-ink-3" />
            ) : (
              <span className="grid size-4 shrink-0 place-items-center rounded-full bg-fill">
                <Face id={s.id} agent={s.agent} size={16} logo={10} />
              </span>
            )}
            <span className="min-w-0 flex-1 truncate">{titleOf(s)}</span>
            <span className="max-w-28 shrink-0 truncate text-xs text-ink-3">{tilde(s.cwd).split("/").filter(Boolean).pop() ?? s.cwd}</span>
          </Menu.Item>
        ))}
        {hits.length > n && (
          <Menu.Item closeOnClick={false} onClick={() => setN((x) => x + STEP)} className={MENU_ITEM}>
            <Ellipsis size={16} className="shrink-0 text-ink-3" />
            <span className="text-ink-3">{t("nav.more", { n: hits.length - n })}</span>
          </Menu.Item>
        )}
      </div>
    </>
  );
}
