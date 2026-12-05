// Agents being added to a channel, shown in it at once (kumo, 2026-12-05: the add page goes as
// 添加 is pressed, the one added is there and 连接中, nothing waited for): a row at the
// conversation's end, as an agent's own, till the server has it joined (its 已加入 line and its
// words follow) or refused.
import { Plug } from "lucide-react";
import { useSyncExternalStore, type ReactNode } from "react";
import { t } from "../../i18n";

type Joining = { key: number; channel: string; name: string; face: ReactNode };

let rows: Joining[] = [];
let n = 0;
const subs = new Set<() => void>();
const tell = () => subs.forEach((f) => f());

/** name is being added to channel till p settles. */
export function joining(channel: string, name: string, face: ReactNode, p: Promise<unknown>) {
  const key = ++n;
  rows = [...rows, { key, channel, name, face }];
  tell();
  void p.finally(() => {
    rows = rows.filter((r) => r.key !== key);
    tell();
  });
}

export function JoiningRows({ channel }: { channel: string }) {
  const all = useSyncExternalStore(
    (f) => (subs.add(f), () => void subs.delete(f)),
    () => rows,
  );
  const mine = all.filter((r) => r.channel === channel);
  if (!mine.length) return null;
  return (
    <div className="flex flex-col gap-5">
      {mine.map((r) => (
        <div key={r.key} className="g-fade flex min-w-0 items-start gap-3">
          <span className="grid size-9 shrink-0 place-items-center overflow-hidden rounded-full">{r.face}</span>
          <div className="flex min-w-0 flex-col">
            <span className="truncate text-sm text-ink-2">{r.name}</span>
            <span className="flex h-7 items-center gap-1.5 text-sm text-ink-3 select-none">
              <Plug size={14} aria-hidden className="shrink-0" />
              {t("work.reaching")}
            </span>
          </div>
        </div>
      ))}
    </div>
  );
}
