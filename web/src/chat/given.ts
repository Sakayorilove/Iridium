// What an agent was given, verbatim (kumo, 2026-11-26: "原封不动"): its session's injections
// (GET internal/sessions/{id}/injections, the internal interface; Satori's forward in its record
// carries only the messages, satori.ts relays) matched to the blocks of its record by input id:
// drawn as given, a block of text each, in the 上下文 window (said.tsx GivenText).
import type { Injection } from "../api/types.gen";

/** A record of what was given: its kind (system, turn-prefix, message, tool-result), the text as
 *  the agent got it, and the heads of the message lines its parts name in order ("#9 [who ·
 *  time", "#5–#8 who: "): where those lines begin, a message's words running over several. */
export type GivenRec = { kind: string; text: string; heads: string[] };

type RawPart = { source?: unknown; values?: Record<string, unknown> };

/** The heads of the lines of a channel's context, from a record's parts (assemble's
 *  channel.context.line and .turn fragments). */
export function headsOf(record: unknown): string[] {
  const parts = (record as { parts?: unknown } | null)?.parts;
  if (!Array.isArray(parts)) return [];
  const out: string[] = [];
  for (const p of parts as RawPart[]) {
    const v = (k: string) => String(p.values?.[k] ?? "");
    if (p.source === "prompts:channel.context.line") out.push(`#${v("seq")} [${v("who")} · ${v("time")}`);
    else if (p.source === "prompts:channel.context.turn") out.push(`#${v("from")}–#${v("to")} ${v("who")}: `);
  }
  return out;
}

const recOf = (record: unknown): GivenRec | undefined => {
  const r = record as { kind?: unknown; text?: unknown } | null;
  return typeof r?.text === "string" && r.text ? { kind: typeof r.kind === "string" ? r.kind : "", text: r.text, heads: headsOf(record) } : undefined;
};

/** What a session was given, by the input each was given as; system: its system prompt (the
 *  latest kept: the one its agent runs with now). verbatim: the session is shown as given.
 *
 *  The rule (kumo, 2026-11-26): verbatim only for an agent that a channel gives its messages
 *  to, a channel member's agent: one with a record of a channel's turn ("turn-prefix": the
 *  "#n: " lines with their <channel-context>, given only where other agents share the channel or
 *  it is in one by a subscription). A person's own chat with one agent stays as it was: its
 *  sender tag ("[网页] ") is not shown in the bubbles of the one who wrote them. */
export function givenOf(list: readonly Injection[] | undefined): { byInput: Map<string, GivenRec>; system?: string; verbatim: boolean } {
  const byInput = new Map<string, GivenRec>();
  let system: string | undefined;
  let verbatim = false;
  // Newest first: the first one for an input is its latest.
  for (const g of list ?? []) {
    const r = recOf(g.record);
    if (!r) continue;
    if (r.kind === "turn-prefix") verbatim = true;
    if (r.kind === "system") system ??= r.text;
    else if (g.input && !byInput.has(g.input)) byInput.set(g.input, r);
  }
  return { byInput, system, verbatim };
}
