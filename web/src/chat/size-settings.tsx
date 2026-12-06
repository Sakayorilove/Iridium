import { useId, useRef, useState, type ComponentType, type ReactNode } from "react";
import { t } from "../i18n";
import { chatSizeLimits, setChatSize, useChatSizes, type ChatSizeKind } from "./size";

type RowComponent = ComponentType<{ label: ReactNode; children: ReactNode }>;

export function ChatSizeRows({ Row }: { Row: RowComponent }) {
  const sizes = useChatSizes();
  return (
    <>
      <SizeRow Row={Row} kind="sender" label={t("me.senderSize")} value={sizes.sender} />
      <SizeRow Row={Row} kind="body" label={t("me.bodySize")} value={sizes.body} />
    </>
  );
}

function SizeRow({ Row, kind, label, value }: { Row: RowComponent; kind: ChatSizeKind; label: string; value: number }) {
  const id = useId();
  const [draft, setDraft] = useState<string>();
  const beforeEdit = useRef(value);
  const { min, max } = chatSizeLimits[kind];

  return (
    <Row label={<label htmlFor={id}>{label}</label>}>
      <span className="flex min-w-0 items-center gap-1.5">
        <input
          id={id}
          aria-describedby={`${id}-unit`}
          type="number"
          inputMode="decimal"
          min={min}
          max={max}
          step="any"
          required
          value={draft ?? String(value)}
          onFocus={() => {
            beforeEdit.current = value;
          }}
          onChange={(e) => {
            const input = e.currentTarget;
            setDraft(input.value);
            if (input.validity.valid) setChatSize(kind, input.valueAsNumber);
          }}
          onBlur={(e) => {
            if (!e.currentTarget.validity.valid) setChatSize(kind, beforeEdit.current);
            setDraft(undefined);
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return;
            if (e.key === "Enter") {
              e.preventDefault();
              if (e.currentTarget.reportValidity()) e.currentTarget.blur();
            } else if (e.key === "Escape") {
              e.preventDefault();
              e.stopPropagation();
              setChatSize(kind, beforeEdit.current);
              e.currentTarget.blur();
            }
          }}
          className="h-8 w-24 min-w-0 rounded-md border border-edge bg-paper px-2 text-right text-base tabular-nums user-invalid:border-err pointer-coarse:h-10"
        />
        <span id={`${id}-unit`} className="shrink-0 text-sm text-ink-3">px</span>
      </span>
    </Row>
  );
}
