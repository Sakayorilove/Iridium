// "#n" in a channel's words, a key to message n (lib.ts refSpans).
import { describe, expect, test } from "vitest";
import { linkNicks, nickParts, prSpans, refSpans, seqOfURL } from "../src/chat/channel/lib";
import { pullOfURL } from "../src/chat/pull";

const seqs = (text: string, end = 500) => refSpans(text, end).map((s) => s.seq);

describe("refSpans", () => {
  test("numbers standing by themselves, side by side", () => {
    expect(seqs("看 #462")).toEqual([462]);
    expect(seqs("#130/#147 漏掉的")).toEqual([130, 147]);
    expect(seqs("#70、#74 定稿")).toEqual([70, 74]);
    expect(seqs("(#462)，#1。")).toEqual([462, 1]);
    expect(seqs("（#9）")).toEqual([9]);
    expect(seqs("#12, #13.")).toEqual([12, 13]);
  });
  test("where it is the message's own: spans its text", () => {
    const [s] = refSpans("ok #42 here", 100);
    expect(s).toEqual({ from: 3, to: 6, seq: 42 });
  });
  test("none in code, an address, a colour, a unit, a heading, an entity, a word", () => {
    expect(seqs("`#12` and\n```\n#13\n```\n#14")).toEqual([14]);
    expect(seqs("https://github.com/x/y/pull/3#123 and www.a.b/#5")).toEqual([]);
    expect(seqs("color #333a #12px #fff #1e1e1e")).toEqual([]);
    expect(seqs("# 123\n## 5")).toEqual([]);
    expect(seqs("&#123; a#12 _#3 ##4")).toEqual([]);
    expect(seqs("[see #12](https://x) then #13")).toEqual([13]);
    expect(seqs("v1.#2 #1.5")).toEqual([]);
    expect(seqs("#0 #012")).toEqual([]);
  });
  test("a bare #n is a message's, after PR too; a PR's is owner/repo#n (kumo, 2026-12-01)", () => {
    expect(seqs("PR #75 和 #76")).toEqual([75, 76]);
    expect(seqs("kumoSleeping/Iridium#77 PR#6")).toEqual([]);
  });
  test("only those the channel has", () => {
    expect(seqs("#1 #500 #501", 500)).toEqual([1, 500]);
    expect(seqs("#1", 0)).toEqual([]);
  });
});

describe("in the words", () => {
  test("a person's: plain, nicks and numbers in order", () => {
    expect(nickParts("@a 看 #3", ["a"], 10)).toEqual([{ nick: "a" }, " 看 ", { seq: 3 }]);
    expect(nickParts("@a 看 #3", ["a"])).toEqual([{ nick: "a" }, " 看 #3"]);
  });
  test("an agent's Markdown: links", () => {
    const md = linkNicks("@a 见 #3，`#4`", ["a"], 10);
    expect(md).toBe("[@a](ir:member/a) 见 [#3](ir:seq/3)，`#4`");
    expect(seqOfURL("ir:seq/3")).toBe(3);
    expect(seqOfURL("ir:seq/x")).toBeUndefined();
  });
  test("a pull request named owner/repo#n: a link to its address; not in code, an address or a word", () => {
    expect(linkNicks("合了 kumoSleeping/Iridium#123，见 #3", [], 10)).toBe("合了 [kumoSleeping/Iridium#123](https://github.com/kumoSleeping/Iridium/pull/123)，见 [#3](ir:seq/3)");
    expect(prSpans("`a/b#1` https://x.y/a/b#2 x.a/b#3 [a/b#4](u) a/b#5x")).toEqual([]);
    expect(pullOfURL("https://github.com/kumoSleeping/Iridium/pull/123/files")).toEqual({ owner: "kumoSleeping", repo: "Iridium", n: 123 });
    expect(pullOfURL("https://github.com/kumoSleeping/Iridium/issues/123")).toBeUndefined();
    expect(pullOfURL("https://github.com/kumoSleeping/../pull/1")).toBeUndefined();
    expect(pullOfURL("https://github.com/-x/y/pull/1")).toBeUndefined();
    expect(prSpans("a/..#1 a/b.git#2")).toEqual([]);
  });
});
