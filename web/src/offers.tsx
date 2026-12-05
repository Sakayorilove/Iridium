// What this Iridium offers another over a Link (docs/link.md): the kinds of agent it has, each
// a row checked as pressed (kumo, 2026-12-05: a check, not a switch), none at first. No role is listed (kumo, 2026-12-05: a role is no agent);
// a kind switched on is offered with the roles kept of it, which the other Iridium lists under
// this one's name beside the kind (the + panel, chat/channel/top.tsx). The same rows where a Link
// is made (manage.tsx NewLink) and where another Iridium's asking is allowed, which links back
// (manage.tsx PairDetail, confirms.tsx PairCard). The other Iridium's name there too (useLinkName).
import { useState } from "react";
import type { Agent, ServerLinkOffer } from "./api/types.gen";
import { useAgents } from "./data";
import { t } from "./i18n";
import { useRoles } from "./roles";
import { Unfold } from "./rows";
import { badName } from "./toast";
import { Check } from "lucide-react";
import { agentName, cn, Logo } from "./ui";

/** What the other Iridium of a Link is called here, typed as the Link is made or another
 *  Iridium's asking is allowed (docs/link.md "名字"): none typed, hint (what it is called then).
 *  input, its box; said, why the gate refused it, under it (refused: e was that, said so). */
export function useLinkName(hint: string, box: string) {
  const [name, setName] = useState("");
  const [why, setWhy] = useState("");
  const [bad, setBad] = useState(false);
  const input = (
    <input
      value={name}
      maxLength={12}
      onChange={(e) => (setName(e.target.value), setBad(false))}
      placeholder={hint}
      aria-label={t("term.name")}
      aria-invalid={bad || undefined}
      autoCapitalize="none"
      autoCorrect="off"
      spellCheck={false}
      className={box}
    />
  );
  const said = (
    <Unfold open={bad}>
      <p role="alert" className="m-0 text-xs text-err">
        {why}
      </p>
    </Unfold>
  );
  const refused = (e: unknown) => {
    const w = badName(e);
    if (w) (setWhy(w), setBad(true));
    return !!w;
  };
  return { name: name.trim(), input, said, refused };
}

/** The kinds of agent here that may be offered, those chosen as a Link's offers, and the rows. */
export function useOffers() {
  const kinds = (useAgents().data ?? []).filter((x) => !x.missing).map((x) => x.agent);
  const [on, setOn] = useState<Agent[]>([]);
  const flip = (a: Agent) => setOn((v) => (v.includes(a) ? v.filter((x) => x !== a) : [...v, a]));
  const roles = useRoles();
  const chosen: ServerLinkOffer[] = [];
  // A login there is named once: a role named as a kind, or as a role before it, is not offered.
  const named = new Set<string>(kinds);
  for (const a of kinds.filter((k) => on.includes(k))) {
    chosen.push({ login: a, agent: a });
    for (const r of roles) {
      const name = r.name.trim();
      if (r.agent !== a || !name || name.includes("/") || new TextEncoder().encode(name).length > 64 || named.has(name)) continue;
      named.add(name);
      chosen.push({ login: name, role: r.id, agent: a });
    }
  }
  const rows = (
    <div className="flex flex-col text-sm">
      {kinds.map((a) => {
        const lit = on.includes(a);
        return (
          <button key={a} type="button" role="checkbox" aria-checked={lit} onClick={() => flip(a)} className="no-ring flex h-9 items-center gap-2 rounded-md text-left pointer-coarse:h-11">
            <span className={cn("grid w-5 shrink-0 place-items-center transition-[opacity,filter] duration-(--dur-2)", !lit && "opacity-35 grayscale")}>
              <Logo agent={a} size={15} />
            </span>
            <span className={cn("min-w-0 flex-1 truncate transition-colors duration-(--dur-2)", lit ? "text-ink" : "text-ink-3")}>{agentName(a)}</span>
            <span className="grid size-4 shrink-0 place-items-center text-ink">{lit && <Check size={15} />}</span>
          </button>
        );
      })}
    </div>
  );
  return { chosen, rows };
}
