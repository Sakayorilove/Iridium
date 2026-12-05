// Agents being added to a channel, said in it at once as Iridium's own line, "正在邀请 X" (kumo,
// 2026-12-06: a row drawn as the agent's own, 连接中, then taken away, then the server's 已加入
// line, then the agent: it came, went and came again). The line stays till the server's
// "X 已加入" is in the conversation, which takes its place; then the agent's words follow as
// any. Refused: it goes, the toast says why.
import { LoaderCircle } from "lucide-react";
import { useSyncExternalStore } from "react";
import { t, useLang } from "../../i18n";
import { Line } from "../said";
import type { Msg } from "./lib";
import { heldLog } from "./log";

/** after: the channel's last message as it was asked; member: the one the server added, once it
 *  answered. */
export type Joining = { key: number; channel: string; name: string; after: number; member?: string };

let rows: Joining[] = [];
let n = 0;
const subs = new Set<() => void>();
const tell = () => subs.forEach((f) => f());
const drop = (key: number) => {
  rows = rows.filter((r) => r.key !== key);
  tell();
};

/** Answered, its 已加入 line not come after this long (a stream behind): it goes all the same. */
const WAIT = 4000;

/** name is being added to channel till p settles: with the member it added ("": not known), or
 *  null (refused). */
export function joining(channel: string, name: string, p: Promise<string | null>) {
  const key = ++n;
  rows = [...rows, { key, channel, name, after: heldLog(channel)?.end ?? 0 }];
  tell();
  void p
    .catch(() => null)
    .then((member) => {
      if (member === null) return drop(key);
      if (member) {
        rows = rows.map((r) => (r.key === key ? { ...r, member } : r));
        tell();
      }
      setTimeout(() => drop(key), WAIT);
    });
}

/** The ones still to be said here: each whose 已加入 line is not in msgs yet. A join after one's
 *  start is its own: of the member it added, else (not answered yet) the first that is no
 *  other's. */
export function waiting(mine: Joining[], msgs: Msg[]): Joining[] {
  if (!mine.length) return mine;
  const joins = msgs.filter((m) => m.event?.type === "join");
  const taken = new Set<number>();
  const has = (r: Joining) => {
    const j = joins.find((m) => !taken.has(m.n) && m.n > r.after && (r.member ? m.event?.member === r.member : !mine.some((o) => o.member && o.member === m.event?.member)));
    if (j) taken.add(j.n);
    return !!j;
  };
  // Those that know their member first: one not answered yet takes no join that is another's.
  const said = new Set(mine.filter((r) => r.member && has(r)).map((r) => r.key));
  for (const r of mine) if (!r.member && has(r)) said.add(r.key);
  return mine.filter((r) => !said.has(r.key));
}

export function JoiningRows({ channel, msgs }: { channel: string; msgs: Msg[] }) {
  useLang();
  const all = useSyncExternalStore(
    (f) => (subs.add(f), () => void subs.delete(f)),
    () => rows,
  );
  const shown = waiting(
    all.filter((r) => r.channel === channel),
    msgs,
  );
  if (!shown.length) return null;
  return (
    <div className="flex flex-col">
      {shown.map((r) => (
        <Line key={r.key} tail={<LoaderCircle size={12} className="shrink-0 animate-spin" aria-hidden />}>
          {t("channel.event.inviting", { nick: r.name })}
        </Line>
      ))}
    </div>
  );
}
