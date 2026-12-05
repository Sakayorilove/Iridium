// A message of yours given to agents none has taken yet (it waits in a queue) has a small key at
// its mark's place, which takes it back (said.tsx WithdrawKey; kumo, 2026-12-06): it fades in as
// it starts to wait and out as it is taken, the bubble never moving; a command waiting for its
// agent (Pending) has it where the clock was.
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { waitingSeqs } from "../src/chat/channel/lib";
import { Pending, YouBubble, type Withdraw } from "../src/chat/said";
import { t } from "../src/i18n";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const who = { kind: "you" as const, name: "Ann", device: "none" as const };
const frame = () => act(() => new Promise<void>((r) => requestAnimationFrame(() => r())));

function mount() {
  const box = document.body.appendChild(document.createElement("div"));
  const root: Root = createRoot(box);
  return { box, root, key: () => box.querySelector<HTMLButtonElement>(`button[aria-label="${t("msg.takeBack")}"]`), done: () => (act(() => root.unmount()), box.remove()) };
}

test("the key comes as the message waits, takes it back, and fades as it is taken", async () => {
  const m = mount();
  const press = vi.fn(async () => {});
  const draw = (on: boolean) => act(() => m.root.render(<YouBubble text="hello" who={who} withdraw={{ on, press } satisfies Withdraw} />));
  // Taken at once: no key at all.
  draw(false);
  expect(m.key()).toBeNull();
  // Waiting: there, then shown (it fades in from hidden).
  draw(true);
  expect(m.key()).not.toBeNull();
  await frame();
  const key = m.key()!;
  expect(key.hasAttribute("data-on")).toBe(true);
  expect(key.disabled).toBe(false);
  // Absolute in the bubble's corner: it moves nothing.
  expect(key.className).toMatch(/\babsolute\b/);
  await act(async () => key.click());
  expect(press).toHaveBeenCalledTimes(1);
  // Taken by the agents: it fades out, no longer pressed or read.
  draw(false);
  await frame();
  expect(m.key()?.hasAttribute("data-on")).toBe(false);
  expect(m.key()?.disabled).toBe(true);
  expect(m.key()?.getAttribute("aria-hidden")).toBe("true");
  m.done();
});

test("a command waiting for its agent: the key where the clock was", async () => {
  const m = mount();
  const s = { key: "c", from: 0, text: "/compact", files: [], input: "11111111-1111-4111-8111-111111111111", queued: true, at: 1, to: "s1" };
  const draw = (w?: Withdraw) => act(() => m.root.render(<Pending s={s} who={who} retry={async () => {}} drop={() => {}} withdraw={w} />));
  // No way to take it back: the clock, as before.
  draw();
  expect(m.box.querySelector('[role="status"]')).not.toBeNull();
  expect(m.key()).toBeNull();
  draw({ on: true, press: async () => {} });
  await frame();
  expect(m.box.querySelector('[role="status"]')).toBeNull();
  expect(m.key()?.hasAttribute("data-on")).toBe(true);
  // Taken by its agent: neither.
  draw({ on: false, press: async () => {} });
  await frame();
  expect(m.box.querySelector('[role="status"]')).toBeNull();
  expect(m.key()?.hasAttribute("data-on")).toBe(false);
  m.done();
});

test("which messages of a channel wait: in any of its agents' queues, a command none", () => {
  const q = (id: string, channel?: string, seq?: number) => ({ id, text: "x", from: "Ann", at: 0, ...(channel ? { channel } : {}), ...(seq ? { seq } : {}) });
  // Message 3 waits for two agents, 5 for one; a command of c, and 4 of another channel, are none of it.
  expect(waitingSeqs("c", [[q("a", "c", 5), q("b", "c", 3)], undefined, [q("d", "c", 3), q("e", "c"), q("f", "o", 4), q("g")]])).toBe("3,5");
  // Taken by the last agent that had it: no longer.
  expect(waitingSeqs("c", [[q("a", "c", 5)], [], []])).toBe("5");
  expect(waitingSeqs("c", [[], undefined])).toBe("");
});
