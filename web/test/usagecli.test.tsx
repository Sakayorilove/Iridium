// CLI 补发统计 (docs/terminal-design.md 六): what CLI agents run in web terminals used, counted from
// their transcripts, is a line of its own in the 模型 table, right under its model's line, its logo
// marked with a terminal; the lines above it stay what went through Iridium. A model used only by
// CLIs stands where its figures put it. The person it is counted to has it among their own.
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, test } from "vitest";
import type { UsageRow } from "../src/api/types.gen";
import { t } from "../src/i18n";
import { ModelTable, summarize, withCLIUnder } from "../src/usage";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const row = (terminal: string, model: string, cost: number, cli?: boolean): UsageRow => ({ day: "2026-12-06", terminal, agent: "claude", model, turns: 1, input: 10, output: 1, cacheRead: 30, cacheWrite: 0, costUsd: cost, ...(cli ? { cli } : {}) });
const rows = [row("kumo", "claude-opus-5-5", 2), row("kumo", "claude-opus-5-5", 1, true), row("neon", "claude-sonnet-5", 3, true), row("neon", "claude-haiku-5-5", 0.5), row("kumo", "claude-opus-5-5", 0.25, true)];

const roots: ReturnType<typeof createRoot>[] = [];
afterEach(() => {
  act(() => roots.splice(0).forEach((r) => r.unmount()));
  document.body.innerHTML = "";
});

test("a CLI line comes right under its model's; one of CLIs alone where its figures put it", () => {
  const ms = [
    { key: "a\u0000Sonnet 5\u0000cli", cli: true },
    { key: "a\u0000Opus 5.5" },
    { key: "a\u0000Haiku 5.5" },
    { key: "a\u0000Opus 5.5\u0000cli", cli: true },
  ];
  expect(withCLIUnder(ms).map((m) => m.key)).toEqual(["a\u0000Sonnet 5\u0000cli", "a\u0000Opus 5.5", "a\u0000Opus 5.5\u0000cli", "a\u0000Haiku 5.5"]);
});

test("each login's models: through Iridium and from its CLIs apart; the chart's parts not split", () => {
  const s = summarize(rows, null, (x) => x.cost);
  const kumo = s.byLogin.find((x) => x.id === "kumo")!;
  expect(kumo.models.map((m) => [m.model, !!m.cli, m.sum.cost])).toEqual([
    ["claude-opus-5-5", false, 2],
    ["claude-opus-5-5", true, 1.25],
  ]);
  expect(kumo.sum.cost).toBe(3.25);
  const neon = s.byLogin.find((x) => x.id === "neon")!;
  expect(neon.models.map((m) => [m.model, !!m.cli])).toEqual([
    ["claude-sonnet-5", true],
    ["claude-haiku-5-5", false],
  ]);
});

test("the 模型 table: the CLI lines marked with a terminal, under their models", () => {
  const s = summarize(rows, null, (x) => x.cost);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  roots.push(root);
  act(() => root.render(<ModelTable logins={s.byLogin} />));
  const names = [...host.querySelectorAll("span.truncate")].map((e) => e.textContent);
  expect(names).toEqual(["Sonnet 5", "Opus 5.5", "Opus 5.5", "Haiku 5.5"]);
  const marks = [...host.querySelectorAll(".cli-mark")];
  expect(marks.length).toBe(2);
  expect(marks.every((m) => m.getAttribute("aria-label") === t("usage.cli"))).toBe(true);
  // The marked lines are the CLIs': Sonnet 5's, and the second Opus 5.5.
  const lines = [...host.querySelectorAll("section > div.contents")];
  expect(lines.map((l) => !!l.querySelector(".cli-mark"))).toEqual([true, false, true, false]);
  expect(lines[2]!.textContent).toContain("$1.25");
});
