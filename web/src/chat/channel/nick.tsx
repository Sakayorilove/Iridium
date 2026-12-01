// A member named among the words of a channel (docs/channels.md; agents, people and apps are
// peers, the user, 2026-11-13): drawn as a session named is (mention.tsx NamedLink), the @ kept
// in front (the user, 2026-11-12), its name, then its face (kumo, 2026-11-17; an agent's own, as
// beside its words, its model's face.tsx; a person's or an app's avatar), underlined; pressed, its card, the one its face opens. The names of all
// (全体成员, 全体Agent) a mark and the words, no key. One form, in a person's words and in an
// agent's Markdown (chat/markdown.tsx, by the link lib.ts linkNicks makes of it).
import { Popover } from "@base-ui/react/popover";
import { Bot, Users } from "lucide-react";
import { createContext, useContext, useRef, useState, type ReactNode } from "react";
import { Avatar, PopSurface } from "../../ui";
import { Face } from "./face";
import { Worded } from "../mention";
import { fromSatori } from "../refs";
import { ALL_AGENTS, ALL_MEMBERS, nickParts, type AgentRow } from "./lib";
import { CARD_POP } from "./profilecard";

/** The channel's members as words may name them: its agents, its people and apps (person rows:
 *  their name as nick); names, all that an @ may name, the names of all among them; card, what a
 *  press on one opens (done: put it away). channel: which channel; may: the one looking is one of
 *  its people (it may react to a message there and take one back: react.tsx). */
export type Named = { agents: AgentRow[]; people: AgentRow[]; names: string[]; card: (m: AgentRow, done: () => void) => ReactNode; channel?: string; may?: boolean };
export const Nicks = createContext<Named | null>(null);

/** The channel's message numbers as words name them ("#462": lib.ts refSpans): end, the newest
 *  now (read as the words are drawn); jump, to one (channel/jump.ts, as a quote pressed). One
 *  object kept for the page, its fields set as they change: nothing drawn again for a new end. */
export type Seqs = { end: number; jump: (n: number) => void };
export const SeqRefs = createContext<Seqs | null>(null);

/** A message's number named in the words: pressed, the message itself, shown softly a moment.
 *  Not underlined: a pull request's name is (pull.tsx; kumo, 2026-12-01, the two told apart). */
export function SeqLink({ n }: { n: number }) {
  const seqs = useContext(SeqRefs);
  if (!seqs) return <>#{n}</>;
  return (
    <button type="button" onClick={() => seqs.jump(n)} className="rounded-sm font-medium text-ink-2 tabular-nums hover:text-ink">
      #{n}
    </button>
  );
}

/** All that an @ may name in a channel of these. */
export const namesOf = (agents: AgentRow[], people: AgentRow[]) => [...agents.map((a) => a.nick), ...people.map((p) => p.nick), ALL_MEMBERS, ALL_AGENTS].filter(Boolean);

const LINK = "inline-flex max-w-full items-baseline gap-1 rounded-sm align-baseline text-ink";

export function NickLink({ nick }: { nick: string }) {
  const ch = useContext(Nicks);
  const [open, setOpen] = useState(false);
  const key = useRef<HTMLButtonElement>(null);
  const w = nick.toLowerCase();
  const all = w === ALL_MEMBERS.toLowerCase() ? Users : w === ALL_AGENTS.toLowerCase() ? Bot : undefined;
  if (ch && all) {
    const Mark = all;
    return (
      <span className={LINK}>
        <span className="-mr-0.5 text-ink-3">@</span>
        <span className="min-w-0 font-medium [overflow-wrap:anywhere]">{nick}</span>
        <Mark size={13} className="shrink-0 self-center text-ink-2" />
      </span>
    );
  }
  const m = ch && (ch.agents.find((x) => x.nick.toLowerCase() === w) ?? ch.people.find((x) => x.nick.toLowerCase() === w));
  if (!ch || !m) return <>@{nick}</>;
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        render={
          <button ref={key} type="button" className={`${LINK} underline decoration-ink-4 underline-offset-2 hover:decoration-ink-2`}>
            <span className="-mr-0.5 text-ink-3">@</span>
            <span className="min-w-0 [overflow-wrap:anywhere]">{m.nick}</span>
            <span className="self-center">{m.person ? <Avatar src={m.avatar} name={m.nick} size={14} /> : <Face id={m.session} agent={m.agent} size={14} />}</span>
          </button>
        }
      />
      <PopSurface anchor={key.current} still className={CARD_POP}>{ch.card(m, () => setOpen(false))}</PopSurface>
    </Popover.Root>
  );
}

/** A person's words in a channel: what they name drawn in place (Worded), the members they name
 *  too. Outside a channel's page (no members given): the words as Worded draws them. */
export function NickWords({ text, n }: { text: string; n?: number }) {
  const ch = useContext(Nicks);
  const seqs = useContext(SeqRefs);
  if (!ch) return <Worded text={text} />;
  // An <at> written in them reads as "@nick" (Satori's elements and Markdown mixed).
  const words = fromSatori(text, (session) => ch.agents.find((a) => a.session === session)?.nick);
  const parts = nickParts(words, ch.names, seqs ? Math.max(seqs.end, n ?? 0) : 0);
  return <>{parts.map((p, i) => (typeof p === "string" ? <Worded key={i} text={p} /> : "nick" in p ? <NickLink key={i} nick={p.nick} /> : <SeqLink key={i} n={p.seq} />))}</>;
}
