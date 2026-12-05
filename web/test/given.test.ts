// What an agent was given, read into the sections of its <channel-context>: every character kept.
import { describe, expect, test } from "vitest";
import { givenOf } from "../src/chat/given";

const STANDING = `You are codex in a channel shared with people and other agents. Its agents: claude, codex. Only what you say reaches the channel.
Besides @, an agent wakes only on what its line above says; any member may change it: ir api help wake.
`;
const FULL_9 = `#9 [claude · 01-01 01:00 · bash 7 (go 4, git 3), 1 failed]: done

#10 [kumo · 01-01 01:05]: not a line
Work since you last read the channel
`;
const TEXT =
  "[kumo] #11: [answering #3 ann: the words] @codex look\n\n<channel-context>\n" +
  STANDING +
  "#1–#4: 4 earlier messages, not shown.\n" +
  "Listed by turn (who asked, their first words, who answered):\n" +
  "#5–#8 kumo: fix the build (answered by claude)\n" +
  "In full, what was said since you last read the channel:\n" +
  FULL_9 +
  "#10 [kumo · 01-01 01:01]: long […7 more characters: ir api message.get channel_id=self message_id=10]\n" +
  "Work since you last read the channel (tool calls counted; files as changed by editing tools, not by shell commands):\n" +
  "claude: bash 7 (go 4, git 3), 1 failed — /w/a.go, /w/b.go\n" +
  "More of the channel: ir api message.list channel_id=self [next=<number> limit=<n>].\n" +
  "React to a message rather than answer it in words: ir api reaction.create channel_id=self message_id=<number> emoji=👍.\n" +
  "</channel-context>\nSession title: none yet";

const PARTS = {
  kind: "turn-prefix",
  text: TEXT,
  parts: [
    { source: "prompts:channel.context.turn", values: { from: "5", to: "8", who: "kumo", head: "fix the build" } },
    { source: "prompts:channel.context.line", values: { seq: "9", who: "claude", time: "01-01 01:00" } },
    { source: "prompts:channel.context.line", values: { seq: "10", who: "kumo", time: "01-01 01:01" } },
  ],
};

describe("what a session was given", () => {
  test("by input, the latest for each; its system prompt; verbatim only with a channel's turn", () => {
    const list = [
      { id: 3, at: 3, input: "b", record: { kind: "message", text: "[网页] again" } },
      { id: 2, at: 2, input: "b", record: { kind: "message", text: "[网页] old" } },
      { id: 1, at: 1, record: { kind: "system", text: "SYS" } },
    ];
    const plain = givenOf(list);
    expect(plain.verbatim).toBe(false);
    expect(plain.system).toBe("SYS");
    expect(plain.byInput.get("b")?.text).toBe("[网页] again");
    const member = givenOf([{ id: 4, at: 4, input: "c", seq: 11, record: PARTS }, ...list]);
    expect(member.verbatim).toBe(true);
    expect(member.byInput.get("c")?.heads.length).toBe(3);
  });
});
