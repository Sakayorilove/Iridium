// The page a channel's + opens (kumo, 2026-12-05: a page as the settings', not a panel of
// menus): at the left where an agent comes from (this Iridium, each Iridium linked by its name,
// Satori's Bots), at the right what there is to add from it. An agent of another Iridium is
// added as one of this one's is: any number, each by its own name (docs/link.md "座位").
import { Dialog } from "@base-ui/react/dialog";
import { useQueryClient } from "@tanstack/react-query";
import { Check, ChevronLeft, LoaderCircle, Plus, UsersRound, X } from "lucide-react";
import { useLayoutEffect, useState, type ReactNode } from "react";
import { api } from "../../api/client";
import { useQuery } from "../../api/query";
import type { Agent, App, ChannelMembers, Login, Role } from "../../api/types.gen";
import { agentsQ, isComputer, useApps } from "../../data";
import { FileWindow } from "../../file-window";
import { t, useLang } from "../../i18n";
import { ItemRow } from "../../itemrow";
import { Pills } from "../../pills";
import { RoleFace, roleStart, useRoles } from "../../roles";
import { Row as ListRow } from "../../sidebar";
import { useList, useSession } from "../../store";
import { errText, toast, toasts } from "../../toast";
import { agentName, AGENTS, Avatar, cn, IconKey, Logo, PeerFace, ServerFace } from "../../ui";
import { choicesQ, draftDefault, draftEffort, HERE, pickedEffort } from "../choices";
import { useMembers } from "./gate";
import { useAdd, wakeOn, WAKES, type Wake } from "./invite";
import { memberError } from "./key";
import { intendChoices } from "./pick";
import { hasApp, hasLogin, isSeat, loginOf, peopleOf, pressApp, pressLogin } from "./setup";

const LOCAL = "";
const SATORI = "\u0000satori";
const FACE = 36;

function Disc({ children }: { children: ReactNode }) {
  return (
    <span className="grid place-items-center rounded-full g-disc text-ink-2" style={{ width: FACE, height: FACE }}>
      {children}
    </span>
  );
}

function Group({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col pt-3">
      {title && <span className="pb-1 text-[11px] leading-4 text-ink-4">{title}</span>}
      <div className="flex flex-col">{children}</div>
    </section>
  );
}

function Pick({ id, face, name, line, on, off, onClick }: { id: string; face: ReactNode; name: ReactNode; line?: ReactNode; on: boolean; off?: boolean; onClick: () => void }) {
  return <ListRow depth={0} bare flip={`add:${id}`} face icon={face} faded={off} label={<span className="min-w-0 truncate">{name}</span>} sub={line === undefined ? undefined : <span className="truncate">{line}</span>} selected={on} onClick={onClick} />;
}

const hex4 = () => Math.floor(Math.random() * 0x10000).toString(16).padStart(4, "0");

/** The one being added, said at once (the page is gone by then) till it has joined. */
function joining(name: string, p: Promise<unknown>) {
  const id = toast(`${name} · ${t("top.connecting")}`, { timeout: 60000 });
  void p.finally(() => toasts.close(id));
}

const KEY = "g-press flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-md bg-ink px-4 text-sm text-paper disabled:opacity-40 pointer-coarse:h-11";

function WakePills({ wake, setWake }: { wake: Wake; setWake: (w: Wake) => void }) {
  return <Pills label={t("wake.label", { w: "" })} value={wake} onChange={setWake} options={WAKES.map((w) => ({ value: w, label: t(`wake.${w}`) }))} />;
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-11 flex-wrap items-center justify-between gap-x-3 gap-y-1 px-2 text-sm">
      <span className="shrink-0 text-ink-2">{label}</span>
      <span className="flex min-w-0 items-center justify-end">{children}</span>
    </div>
  );
}

export function AddPage({ id, open, onOpenChange }: { id: string; open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <FileWindow className="@container h-[min(640px,86dvh)] sm:h-[min(720px,90dvh)]">{open && <Body id={id} done={() => onOpenChange(false)} />}</FileWindow>
    </Dialog.Root>
  );
}

function Body({ id, done }: { id: string; done: () => void }) {
  useLang();
  const d = useApps().data;
  const [el, setEl] = useState<HTMLDivElement | null>(null);
  const [wide, setWide] = useState(true);
  useLayoutEffect(() => {
    if (!el) return;
    const see = () => setWide(el.clientWidth >= 640);
    see();
    const ro = new ResizeObserver(see);
    ro.observe(el);
    return () => ro.disconnect();
  }, [el]);
  const peers = (d?.apps ?? []).filter((a) => a.type === "iridium");
  const bots = (d?.apps ?? []).filter((a) => a.type !== "iridium" && !isComputer(a));
  // This Iridium chosen at first, narrow or wide (kumo, 2026-12-05: most add one of its own); narrow,
  // 返回 shows the list.
  const [sel, setSel] = useState<string | null>(LOCAL);
  const at = sel;
  const peer = peers.find((a) => a.id === at);
  const members = useMembers(id);
  // The channel's first agent is woken by the one adding it; one after, by its @ alone.
  const [picked, setWake] = useState<Wake | null>(null);
  const wake: Wake = picked ?? ((members?.members ?? []).some((m) => m.session) ? "at" : "self");
  const list = (
    <>
      <Group>
        <Pick id="local" face={<PeerFace size={FACE} />} name="Iridium" on={at === LOCAL} onClick={() => setSel(LOCAL)} />
        {peers.map((a) => (
          <Pick key={a.id} id={a.id} face={<PeerFace src={a.avatar} size={FACE} />} name={a.name} line={a.far ? undefined : a.online ? t("far.old") : t("status.offline")} off={!a.far} on={at === a.id} onClick={() => setSel(a.id)} />
        ))}
      </Group>
      {bots.length > 0 && (
        <Group>
          <Pick id="satori" face={<Disc><UsersRound size={17} /></Disc>} name="Satori" on={at === SATORI} onClick={() => setSel(SATORI)} />
        </Group>
      )}
    </>
  );
  const detail = at === null ? null : at === SATORI ? <Bots id={id} apps={bots} /> : peer ? <Far key={peer.id} id={id} done={done} app={peer} logins={(d?.logins ?? []).filter((l) => l.app === peer.id)} wake={wake} setWake={setWake} /> : <Local id={id} done={done} wake={wake} setWake={setWake} />;
  return (
    <div ref={setEl} className="relative flex min-h-0 flex-1 flex-col">
      <Dialog.Title className="sr-only">{t("channel.invite")}</Dialog.Title>
      <Dialog.Close render={<IconKey label={t("nav.close")} className={cn("absolute z-10", wide ? "top-[22px] right-3" : "top-2 right-2 pointer-coarse:top-1.5")} />}>
        <X size={17} />
      </Dialog.Close>
      {wide ? (
        <div className="grid min-h-0 flex-1 grid-cols-[16rem_minmax(0,1fr)] gap-2">
          <div className="no-bar flex min-h-0 flex-col overflow-y-auto border-r border-rail-edge bg-rail px-2 pt-3 pb-4">{list}</div>
          <div className="no-bar flex min-h-0 flex-col overflow-y-auto pt-3 pr-5 pb-6 pl-2">{detail}</div>
        </div>
      ) : at !== null ? (
        <div key={at} className="g-slide flex min-h-0 flex-1 flex-col">
          <div className="flex h-12 shrink-0 items-center px-3 pointer-coarse:h-13">
            <IconKey label={t("nav.back")} onClick={() => setSel(null)} className="-ml-1">
              <ChevronLeft size={17} />
            </IconKey>
          </div>
          <div className="no-bar flex min-h-0 flex-1 flex-col overflow-y-auto px-4 pb-6">{detail}</div>
        </div>
      ) : (
        <>
          <div className="h-12 shrink-0 pointer-coarse:h-13" />
          <div className="no-bar min-h-0 flex-1 overflow-y-auto px-3 pb-6 *:first:pt-0" data-dir="back">
            {list}
          </div>
        </>
      )}
    </div>
  );
}

function Head({ face, name, state }: { face: ReactNode; name: string; state?: ReactNode }) {
  return (
    <div className="flex min-h-16 items-center gap-3 pr-10 pb-3">
      {face}
      <h2 className="m-0 min-w-0 flex-1 truncate text-xl font-semibold">{name}</h2>
      {state && <span className="shrink-0 text-xs text-ink-3">{state}</span>}
    </div>
  );
}

/** This Iridium's: its roles, then the kinds of agent it runs; one chosen, its model and level,
 *  what wakes it, 添加. */
function Local({ id, done, wake, setWake }: { id: string; done: () => void; wake: Wake; setWake: (w: Wake) => void }) {
  const qc = useQueryClient();
  const row = useList()?.find((x) => x.id === id);
  const far = !!((useSession(id) ?? row)?.machine ?? "");
  const at = far ? HERE : { channel: id };
  const info = useQuery(agentsQ).data;
  const has = info?.filter((a) => !a.missing).map((a) => a.agent) ?? [];
  const kinds = AGENTS.filter((k) => has.includes(k));
  const roles = useRoles();
  // A kind's models asked for as it is chosen, not all five as the page opens (kumo, 2026-12-05:
  // the page came up slowly).
  const [sel, setSel] = useState<{ role?: Role; kind?: Agent } | null>(null);
  const kind = sel?.role?.agent ?? sel?.kind;
  const asked = useQuery({ ...choicesQ((kind ?? "claude") as Agent, at), enabled: !!kind }).data;
  const [model, setModel] = useState("");
  const [level, setLevel] = useState<string | null>(null);
  const choose = (s: { role?: Role; kind?: Agent }) => (setSel(s), setModel(""), setLevel(null), void intendChoices(qc, [(s.role?.agent ?? s.kind) as Agent], at));
  const { send } = draftDefault(asked);
  const using = sel?.role ? (sel.role.model ?? "") : model || send;
  const entry = asked?.models.find((m) => m.value === using || m.resolved === using);
  const levels = entry?.noEffort ? [] : entry?.efforts?.length ? entry.efforts : (asked?.efforts ?? []);
  const effort = level ?? pickedEffort(asked, using);
  const { busy, add } = useAdd(id, wake);
  const go = () => {
    if (!sel || !kind) return;
    const e = draftEffort(asked, using, effort);
    if (sel.role) joining(sel.role.name, add(sel.role.agent as Agent, "", "", "", roleStart(sel.role, { effort: e }), far ? ({ id: "" } as never) : undefined));
    else joining(agentName(kind as Agent), add(kind as Agent, using, e, "", undefined, far ? ({ id: "" } as never) : undefined));
    done(); // at once: the one added shows in the channel as it joins
  };
  return (
    <div className="flex flex-1 flex-col">
      <Head face={<PeerFace size={40} />} name="Iridium" />
      {roles.length > 0 && (
        <Group title={t("manage.roles")}>
          {roles.map((r) => (
            <Pick key={r.id} id={`role:${r.id}`} face={<RoleFace role={r} size={FACE} />} name={r.name} line={agentName(r.agent as Agent)} off={!has.includes(r.agent as Agent)} on={sel?.role?.id === r.id} onClick={() => has.includes(r.agent as Agent) && choose({ role: r })} />
          ))}
        </Group>
      )}
      <Group title="Agent">
        {kinds.map((k) => (
          <Pick key={k} id={`kind:${k}`} face={<Disc><Logo agent={k} size={18} /></Disc>} name={agentName(k)} on={!sel?.role && sel?.kind === k} onClick={() => choose({ kind: k })} />
        ))}
      </Group>
      {sel && (
        <div key={sel.role?.id ?? sel.kind} className="g-fade flex flex-col pt-4">
          {!sel.role && (asked?.models.length ?? 0) > 0 && (
            <Field label={t("composer.model")}>
              <select value={using} onChange={(e) => (setModel(e.target.value), setLevel(null))} aria-label={t("composer.model")} className="no-ring h-9 max-w-56 min-w-0 rounded-md bg-fill px-2 text-sm">
                {asked!.models.map((m) => (
                  <option key={m.value} value={m.value}>
                    {m.name}
                  </option>
                ))}
              </select>
            </Field>
          )}
          {levels.length > 0 && (
            <Field label={t("composer.effort")}>
              <select value={levels.includes(effort) ? effort : ""} onChange={(e) => setLevel(e.target.value)} aria-label={t("composer.effort")} className="no-ring h-9 max-w-56 min-w-0 rounded-md bg-fill px-2 text-sm">
                <option value="">{t("new.botNone")}</option>
                {levels.map((l) => (
                  <option key={l} value={l}>
                    {entry?.effortNames?.[l] ?? l}
                  </option>
                ))}
              </select>
            </Field>
          )}
          <Field label={t("term.wake")}>
            <WakePills wake={wake} setWake={setWake} />
          </Field>
        </div>
      )}
      {sel && (
        <div className="sticky bottom-0 mt-auto flex justify-end px-2 pt-4">
          <button type="button" disabled={busy !== null} onClick={go} className={KEY}>
            {busy !== null ? <LoaderCircle size={15} className="animate-spin" /> : <Plus size={15} />}
            {t("role.add")}
          </button>
        </div>
      )}
    </div>
  );
}

/** Another Iridium's: what it shares here, its roles and then its kinds; one chosen, what it is
 *  called in the channel, what wakes it, 添加: a seat of its own there, any number of them. */
function Far({ id, done, app, logins, wake, setWake }: { id: string; done: () => void; app: App; logins: Login[]; wake: Wake; setWake: (w: Wake) => void }) {
  const qc = useQueryClient();
  const shares = app.shares ?? [];
  const rows = logins.filter((l) => shares.includes(l.id) && (l.approvedAt || 0) > 0 && !isSeat(l.id));
  const kindOf = (l: Login) => (AGENTS.includes(l.id as Agent) ? (l.id as Agent) : undefined);
  const nameOf = (l: Login) => (kindOf(l) ? agentName(kindOf(l)!) : l.name);
  const roles = rows.filter((l) => !kindOf(l));
  const kinds = rows.filter((l) => !!kindOf(l));
  const [sel, setSel] = useState<Login | null>(null);
  const [nick, setNick] = useState("");
  // Its name unless one is written: as a local agent's, the name and four hex letters.
  const [tail] = useState(hex4);
  const byDefault = sel ? `${nameOf(sel)}-${tail}` : "";
  const busy = false;
  const me = useMembers(id)?.me;
  const go = () => {
    if (!sel) return;
    // At once: the page goes, the one added shows in the channel as it joins.
    joining(
      nick.trim() || byDefault,
      api.addMember(id, { agent: "link" as Agent, app: app.id, login: sel.id, nick: nick.trim() || byDefault, on: wakeOn(wake, me), greet: true }).then(
        (ms) => (qc.setQueryData<ChannelMembers>(["members", id], ms), void qc.invalidateQueries({ queryKey: ["apps"] })),
        (e) => toast(memberError(e), { error: true, description: errText(e) }),
      ),
    );
    done();
  };
  const pick = (l: Login) => <Pick key={l.id} id={`far:${app.id}/${l.id}`} face={kindOf(l) ? <Disc><Logo agent={kindOf(l)!} size={18} /></Disc> : <Avatar src={l.avatar} name={l.name} size={FACE} />} name={nameOf(l)} off={!app.far} on={sel?.id === l.id} onClick={() => app.far && (setSel(l), setNick(""))} />;
  return (
    <div className="flex flex-1 flex-col">
      <Head face={<PeerFace src={app.avatar} size={40} />} name={app.name} state={app.far ? undefined : app.online ? t("far.old") : t("status.offline")} />
      {roles.length > 0 && <Group title={t("manage.roles")}>{roles.map(pick)}</Group>}
      {kinds.length > 0 && <Group title="Agent">{kinds.map(pick)}</Group>}
      {sel && app.far && (
        <div key={sel.id} className="g-fade flex flex-col pt-4">
          <Field label={t("term.nick")}>
            <input value={nick} maxLength={32} onChange={(e) => setNick(e.target.value)} placeholder={byDefault} aria-label={t("term.nick")} className="no-ring h-9 w-56 max-w-full min-w-0 rounded-md bg-fill px-2.5 text-sm placeholder:text-ink-4" />
          </Field>
          <Field label={t("term.wake")}>
            <WakePills wake={wake} setWake={setWake} />
          </Field>
        </div>
      )}
      {sel && app.far && (
        <div className="sticky bottom-0 mt-auto flex justify-end px-2 pt-4">
          <button type="button" disabled={busy} onClick={() => void go()} className={KEY}>
            {busy ? <LoaderCircle size={15} className="animate-spin" /> : <Plus size={15} />}
            {t("role.add")}
          </button>
        </div>
      )}
    </div>
  );
}

/** Satori's: the Bots and their logins, each in the channel or not (they are people, not agents:
 *  checked in, one of each). */
function Bots({ id, apps }: { id: string; apps: App[] }) {
  const qc = useQueryClient();
  const d = useApps().data;
  const members = useMembers(id);
  const people = peopleOf(members);
  const all = (d?.apps ?? []).filter((a) => !isComputer(a));
  const ids = all.map((a) => a.id);
  const idsOf = (app: string) => (d?.logins ?? []).filter((l) => l.app === app).map((l) => l.id);
  const guests = new Set((d?.logins ?? []).filter((l) => l.guest).map((l) => loginOf(l.app, l.id)));
  const apart = (m: string) => guests.has(m);
  // A guest (docs/api.md "身份"): its row is whether it enters this channel, pressed where the
  // channel may be given; one in by the channel's group is in by the group.
  const row = useList()?.find((x) => x.id === id);
  const byGroup = (l: Login) => !!row?.workspace && !!l.guilds?.includes(row.workspace);
  const enters = (l: Login) => !!l.channels?.includes(id) || byGroup(l);
  const set = (p: string[]) =>
    void api.setPeople(id, p).then(
      (ms) => (qc.setQueryData<ChannelMembers>(["members", id], ms), void qc.invalidateQueries({ queryKey: ["apps"] })),
      (e) => toast(memberError(e), { error: true }),
    );
  const mark = (on: boolean) => <span className="grid size-4 shrink-0 place-items-center text-ink">{on && <Check size={15} />}</span>;
  return (
    <div className="flex flex-1 flex-col">
      <Head face={<Disc><UsersRound size={19} /></Disc>} name="Satori" />
      {apps.map((a) => {
        const name = a.web ? "Iridium" : a.name;
        const logins = (d?.logins ?? []).filter((l) => l.app === a.id && (!apart(loginOf(a.id, l.id)) || row?.grantable));
        return (
          <Group key={a.id} title={name}>
            <ItemRow id={`${a.id}/*`} face={a.web ? <ServerFace size={FACE} /> : <Avatar src={a.avatar} name={a.name} size={FACE} />} name={t("channel.everyone")} end={mark(hasApp(people, a.id))} onClick={() => set(pressApp(people, ids, idsOf, a.id, members?.me, apart))} />
            {logins.map((l) => (
              <ItemRow key={l.id} id={`${a.id}/${l.id}`} face={<Avatar src={l.avatar} name={l.name} size={FACE} />} name={l.name} end={mark(apart(loginOf(a.id, l.id)) ? enters(l) : hasLogin(people, a.id, l.id, apart))} onClick={() => (apart(loginOf(a.id, l.id)) ? !byGroup(l) && set(enters(l) ? people.filter((p) => p !== loginOf(a.id, l.id)) : [...people, loginOf(a.id, l.id)]) : members?.me !== loginOf(a.id, l.id) && set(pressLogin(people, ids, idsOf, a.id, l.id, members?.me, apart)))} />
            ))}
          </Group>
        );
      })}
    </div>
  );
}
