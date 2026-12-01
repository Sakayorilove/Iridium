// What waits on your yes or no, one at a time (kumo, 2026-12-01; api.Approval): the page the
// desktop app opens in a small window in the corner where the system's notifications are (top
// right on a Mac, bottom right on Windows; internal/desktop/approve.go), at #/approve. The step's
// own card as its session shows it (chat/asks.tsx AskInline), its session over it; answered, the
// next; none left, the window goes (the app's close key). In a browser the same page works, and
// each session's card is where it always is.
import { useEffect } from "react";
import { api, queryClient } from "./api/client";
import { useQuery } from "./api/query";
import { AskInline } from "./chat/asks";
import { Face } from "./chat/channel/face";
import { t, useLang } from "./i18n";
import { ask } from "./irapp";

export const approvalsQ = { queryKey: ["approvals"], queryFn: () => api.approvals(), staleTime: 2_000 } as const;

export function ApprovePage() {
  useLang();
  const q = useQuery({ ...approvalsQ, refetchInterval: 2_000 });
  const all = q.data?.pending ?? [];
  const a = all[0];
  // None left (answered here or elsewhere): the window goes.
  useEffect(() => {
    if (q.isSuccess && !a) ask("win", "close");
  }, [q.isSuccess, a]);
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && ask("win", "close");
    addEventListener("keydown", esc);
    return () => removeEventListener("keydown", esc);
  }, []);
  return (
    <div className="flex h-dvh flex-col gap-2.5 overflow-y-auto bg-paper p-3 text-ink">
      <div className="flex h-6 shrink-0 items-center gap-2 text-xs text-ink-3">
        {a ? (
          <span className="flex min-w-0 items-center gap-2">
            <Face id={a.session!} agent={a.agent!} size={20} logo={12} />
            <span className="min-w-0 truncate text-sm text-ink-2">{a.name || a.session}</span>
          </span>
        ) : (
          <span>{q.isSuccess ? t("approve.none") : ""}</span>
        )}
        {all.length > 1 && <span className="ml-auto shrink-0 tabular-nums">{t("approve.more", { n: all.length - 1 })}</span>}
      </div>
      {a?.ask && <AskInline key={a.id} session={a.session!} ask={a.ask} cwd={a.cwd ?? ""} />}
    </div>
  );
}

/** Asks the list again: something of it was answered or came (the page's list moved). */
export const approvalsChanged = () => void queryClient.invalidateQueries({ queryKey: approvalsQ.queryKey });
