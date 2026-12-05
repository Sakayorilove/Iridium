// The session's system prompt in the 上下文 window (recordwindow.tsx), verbatim. A channel's
// <channel-context> is drawn there as it was given, a block of text (said.tsx GivenText; kumo,
// 2026-12-06: its own sections, 频道上下文, no more).
import { t } from "../i18n";
import { cn } from "../ui";

const MONO = "m-0 font-mono text-xs leading-5 whitespace-pre-wrap [overflow-wrap:anywhere]";

/** The session's system prompt, verbatim: one block at the top of its record. */
export function SystemPrompt({ text }: { text: string }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5 rounded-xl border border-edge px-3.5 py-2.5">
      <div className="text-xs font-medium text-ink-2">{t("channel.systemPrompt")}</div>
      <pre className={cn(MONO, "text-ink-2")}>{text}</pre>
    </div>
  );
}
