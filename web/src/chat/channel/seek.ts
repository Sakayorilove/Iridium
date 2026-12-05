// A message to go to once its conversation is drawn: a hit of the search pressed (jump.tsx). The
// conversation, open or opened now, takes it as its log is in (page.tsx) and goes there as a
// quote pressed does (jump.ts goTo).

let wanted: { channel: string; n: number } | null = null;
const told = new Set<() => void>();

/** Go to message n of channel, now if it is drawn, else once it is. */
export function seek(channel: string, n: number) {
  wanted = { channel, n };
  for (const f of told) f();
}

/** The message channel is to go to, taken: undefined none. */
export function takeSeek(channel: string): number | undefined {
  if (wanted?.channel !== channel) return undefined;
  const n = wanted.n;
  wanted = null;
  return n;
}

/** f told of each seek; the return lets go. */
export function onSeek(f: () => void): () => void {
  told.add(f);
  return () => void told.delete(f);
}
