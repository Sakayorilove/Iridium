import { describe, expect, test } from "vitest";
import type { Usage, UsageRow } from "../src/api/types.gen";
import { byVia, grouped, groupOf, IRIDIUM, VIA } from "../src/usagevia";

const row = (terminal: string, via?: string): UsageRow => ({ day: "2026-12-03", terminal, ...(via ? { via } : {}), agent: "claude", model: "m", turns: 1, input: 1, output: 1, cacheRead: 0, cacheWrite: 0 });
const u: Usage = {
  days: ["2026-12-03"],
  rows: [row("kumo"), row("local"), row("kumo", "pc"), row("bot/u1", "bot"), row("bot"), row("")],
  terminals: {
    kumo: { name: "kumo", app: "ir_web" },
    local: { name: "Iridium", app: "local", host: true },
    pc: { name: "Otae-1", app: "pc" },
    bot: { name: "koishi", app: "bot" },
    "bot/u1": { name: "Uno", app: "bot" },
  },
};

describe("usage by what it came by", () => {
  test("a row that came by an app is a source of its own, named as whose it was", () => {
    const v = byVia(u);
    expect(v.rows.map((r) => r.terminal)).toEqual(["kumo", "local", `pc${VIA}kumo`, `bot${VIA}bot/u1`, "bot", ""]);
    expect(v.terminals[`pc${VIA}kumo`]?.name).toBe("kumo");
    expect(v.terminals[`bot${VIA}bot/u1`]?.name).toBe("Uno");
    // None came by one: as it was.
    const plain = { ...u, rows: [row("kumo")] };
    expect(byVia(plain)).toBe(plain);
  });
  test("Iridium's own first (its logins, the host, one not known), then each app with whose came by it; an app's own TOKEN its own", () => {
    const v = byVia(u);
    expect(groupOf(v, "kumo")).toBe(IRIDIUM);
    expect(groupOf(v, "local")).toBe(IRIDIUM);
    expect(groupOf(v, "")).toBe(IRIDIUM);
    expect(groupOf(v, `pc${VIA}kumo`)).toBe("pc");
    expect(groupOf(v, "bot")).toBe("bot");
    const g = grouped(v, [{ id: `bot${VIA}bot/u1` }, { id: "kumo" }, { id: `pc${VIA}kumo` }, { id: "bot" }, { id: "local" }]);
    expect(g.map((x) => [x.id, x.xs.map((y) => y.id)])).toEqual([
      [IRIDIUM, ["kumo", "local"]],
      ["bot", [`bot${VIA}bot/u1`, "bot"]],
      ["pc", [`pc${VIA}kumo`]],
    ]);
  });
  test("another Iridium linked is a source of its own, its callers there under it, never Iridium's", () => {
    const l: Usage = {
      days: ["2026-12-05"],
      rows: [row("kumo"), row("link:l1/local", "link:l1"), row("link:l1")],
      terminals: {
        kumo: { name: "kumo", app: "ir_web" },
        "link:l1": { name: "otae", app: "link:l1", type: "iridium" },
        "link:l1/local": { name: "Otae", app: "link:l1" },
      },
    };
    const v = byVia(l);
    expect(v.terminals[`link:l1${VIA}link:l1/local`]?.name).toBe("Otae");
    const g = grouped(v, [{ id: "kumo" }, { id: `link:l1${VIA}link:l1/local` }, { id: "link:l1" }]);
    expect(g.map((x) => [x.id, x.xs.map((y) => y.id)])).toEqual([
      [IRIDIUM, ["kumo"]],
      ["link:l1", [`link:l1${VIA}link:l1/local`, "link:l1"]],
    ]);
  });
});
