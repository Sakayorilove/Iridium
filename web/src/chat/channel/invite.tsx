// Adding agents to a channel (docs/channels.md "邀请"; kumo, 2026-11-25), under the + beside the
// members' key at the bar's right (top.tsx). At its top the computers, one picked (AddAgents);
// under them the templates (roles: face and name, a press adds one as that role) and the kinds
// of agent, each row naming the model a press of it uses ("Claude · Opus 5.5": never "default",
// the user, 2026-11-16) and opening the model and effort menu the chat's own model key has. A
// kind's row pressed adds it with that model; a model picked there adds it with that one (kumo,
// 2026-11-15: no filled 添加 key). On a phone (no hover) a press opens the menu, a row there adds.
// The agent joins the channel as a session of its own, ready. The same kind may be added again.
// Beside Iridium's own at the top, each Iridium linked (FarRows): what it shares here, added as
// one of this Iridium's agents is (docs/link.md "无转发").
import { Tall } from "../../create";
import { Menu } from "@base-ui/react/menu";
import { useQueryClient } from "@tanstack/react-query";
import { useQuery } from "../../api/query";
import { LoaderCircle, Mail, Plus } from "lucide-react";
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { api } from "../../api/client";
import type { Agent, AgentChoices, App, ChannelMembers, Login, NewMember, Role, Trigger } from "../../api/types.gen";
import { agentsQ, useMachines } from "../../data";
import { t, useLang } from "../../i18n";
import { MachineFace, type Machine } from "../../machines";
import { picked, RoleFace, RoleLine, roleStart, useRoles, type RoleAs, type RoleNow } from "../../roles";
import { useList, useSession } from "../../store";
import { errText, toast } from "../../toast";
import { AGENTS, agentName, Avatar, cn, Logo, MenuPortal, useLongPress, MENU_ITEM } from "../../ui";
import { joining } from "./joining";
import { isSeat } from "./setup";
import { useMembers } from "./gate";
import { memberError } from "./key";
import { Deeper, POPUP, usePages } from "./pages";
import { choicesQ, draftDefault, draftEffort, draftName, HERE, notePicked, pickedEffort, intendChoices, type At } from "../choices";
import { ahead } from "../../prefetch";
import { PagedRow } from "../../pagedrow";
import { CARD_POP, ProfileCard } from "./profilecard";
import { DraftModels, type Draft } from "./pick";
import { ahead as figAhead } from "../../splash/engine";
import { panelGone, point, unpoint, type Fig } from "../../splash/figure";

/** A row pointed at or come to by the keys: the splash draws what it would add (splash/). */
const pointing = (f: Fig) => ({ onPointerEnter: () => point(f), onFocus: () => point(f) });

/** A row's menu beside it, opened by pointing at it as before, and by a finger held on the row
 *  or the right button too (kumo, 2026-11-25: on a wide touch screen, an unfolded phone, there is
 *  no pointing, and a press adds at once: there was no way to the models). The press that ends a
 *  hold adds nothing. */
function useHeld() {
  const [open, setOpen] = useState(false);
  const set = setOpen;
  const lp = useLongPress(() => set(true), { suppressTouchClick: true });
  // Whether its menu was out as the row was pressed: then a press adds; with none out, a press
  // brings it out, not adding at once (kumo, 2026-11-25: on an unfolded phone, wide but a finger,
  // a tap added with no way to its models). A mouse's pointing brings it out before it presses.
  const was = useRef(false);
  const press = (add: () => void) => () => (was.current ? add() : set(true));
  return { open, set, press, keys: { ...lp, onPointerDown: (e: React.PointerEvent) => ((was.current = open), lp.onPointerDown?.(e)), onContextMenu: (e: React.MouseEvent) => void (lp.onContextMenu(e) || (e.preventDefault(), set(true))) } };
}

/** In a page of the panel (the portrait layout, where nothing is pointed at): while the page is
 *  there the splash draws what it is of. */
function Points({ fig }: { fig: Fig }) {
  useEffect(() => (point(fig), () => unpoint(fig.key)), [fig.key]);
  return null;
}

/** A computer's key at the top (or 应用's): the one picked drawn picked. */
const CHIP = "g-press flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-sm text-ink-2 outline-none select-none hover:g-picked disabled:opacity-40 disabled:grayscale aria-pressed:g-picked aria-pressed:text-ink pointer-coarse:h-9";

export const ITEM = MENU_ITEM;
export { POPUP };

/** What wakes one added beside its @ (kumo, 2026-11-25): only the one adding it (self: the
 *  channel's first agent's at first), only an @ (at: one added after it), or every member's
 *  words (all). A press goes on to the next. */
export type Wake = "self" | "at" | "all";
export const WAKES: Wake[] = ["self", "at", "all"];
export const wakeOn = (w: Wake, me?: string): Trigger[] => (w === "all" ? [{ message: { from: ["*"] } }] : w === "self" && me ? [{ message: { from: [me] } }] : []);

/** Adds an agent to channel id and keeps the members it answers with; it says hello as it
 *  joins (greet; kumo, 2026-11-16). as: as a role (what
 *  roleStart gives; busy is then "role:<id>"). m: Iridium's computer, for a channel whose folder
 *  is at another: in Iridium's scratch folder, ~/Iridium, the server's default (kumo, 2026-12-03;
 *  busy: "/<agent>"). wake: what wakes it beside its @ (Wake; none given, only its @). attach:
 *  the key it starts with pressed (a button's id, pick.tsx). */
export function useAdd(id: string, wake?: Wake, done?: () => void) {
  const qc = useQueryClient();
  const me = useMembers(id)?.me;
  const [busy, setBusy] = useState<string | null>(null);
  // Added: the panel goes at once, its menus with it (kumo, 2026-11-25: it stayed over the
  // channel); the one added is in the conversation, 连接中, till it has joined (joining.tsx).
  const put = (name: string, face: ReactNode, key: string, body: NewMember, after?: () => void) => {
    setBusy(key);
    const p = api.addMember(id, { ...body, ...(wake ? { on: wakeOn(wake, me) } : {}), greet: true }).then(
      (ms) => (qc.setQueryData<ChannelMembers>(["members", id], ms), after?.()),
      (e) => toast(memberError(e), { error: true, description: errText(e) }),
    );
    joining(id, name, face, p.finally(() => setBusy(null)));
    done?.();
    return p;
  };
  /** who: the name and face it shows while it joins (a role's; a kind's own by default). */
  const add = (agent: Agent, model: string, effort: string, preset = "", as?: RoleAs, m?: Machine, attach = "", who?: { name: string; face: ReactNode }) =>
    put(who?.name ?? agentName(agent), who?.face ?? <Logo agent={agent} size={20} />, as ? `role:${as.role}` : m ? `${m.id}/${agent}` : agent, { ...(as ?? { agent, ...(model ? { model } : {}), ...(effort ? { effort } : {}), ...(preset ? { preset } : {}) }), ...(attach ? { attach } : {}), ...(m ? { machine: "host" } : {}) }, () => !as && notePicked(qc, agent, model, effort));
  /** An agent another Iridium runs (docs/link.md "无转发"): login, what app shares here, as a
   *  member called nick. */
  const addFar = (app: string, login: string, nick: string, face: ReactNode) => put(nick, face, `far:${app}/${login}`, { agent: "link" as Agent, app, login, nick }, () => void qc.invalidateQueries({ queryKey: ["apps"] }));
  return { busy, add, addFar };
}

/** A tab beside Iridium's own (AddAgents): its key at the top (face, name) and what it shows. */
export type AddTab = { id: string; face: ReactNode; name: string; body: ReactNode };

/** The agents to add, inside a menu (kumo, 2026-11-25): one row of keys at its top (no bar; paged
 *  by keys at its ends, kumo 2026-12-01: PagedRow), Iridium's own first, then the caller's tabs
 *  (kumo, 2026-12-05: the Bots as one, then each Iridium linked by its name, what it offers right
 *  under it: never a key over them all, which made a third level). Under Iridium's: the templates
 *  (roles) and the kinds of agent Iridium's computer has (kumo, 2026-12-04: an agent runs there
 *  alone). A template whose kind it lacks is drawn faint and not pressed. */
export function AddAgents({ id, wake, setWake, done, tabs = [] }: { id: string; wake: Wake; setWake: (w: Wake) => void; done?: () => void; tabs?: AddTab[] }) {
  useLang();
  const row = useList()?.find((x) => x.id === id);
  const own = (useSession(id) ?? row)?.machine ?? "";
  const machines = useMachines(true);
  const qc = useQueryClient();
  const [picked, setPicked] = useState("");
  // The tab picked; one gone since (its link taken away), Iridium's own.
  const tab = tabs.find((x) => x.id === picked);
  const m = machines.find((x) => x.id === (tab ? "" : picked));
  const host = machines.find((x) => !x.id);
  const waking = { wake, setWake };
  const info = useQuery(agentsQ).data;
  const has = info?.filter((a) => !a.missing).map((a) => a.agent) ?? [];
  // The rows: the kinds it has, in the kinds' own order.
  const kinds = AGENTS.filter((k) => has.includes(k));
  const roles = useRoles();
  const shown = roles;
  const { busy, add } = useAdd(id, wake, done);
  // The server holds the limit (agents an agent started don't count); its 409 says agent 已满.
  const off = busy !== null;
  // Iridium's key pointed at or pressed: one is about to be added, its kinds' models asked of its
  // agents if not known (a probe; kumo, 2026-12-01: on intent alone). Asked as its rows ask (Kind).
  const intend = () => intendChoices(qc, has, own ? HERE : { channel: id });
  // A channel whose folder is at another computer: one added runs at Iridium's, its scratch folder.
  const to = m && own ? m : undefined;
  // The panel gone: the splash is the channel's own again. The templates' faces asked for as it
  // is drawn: one pointed at is there to be drawn.
  useEffect(() => () => panelGone(), []);
  useEffect(() => roles.forEach((r) => r.avatar && figAhead({ key: r.id, src: r.avatar })), [roles]);
  return (
    <>
      {tabs.length > 0 && (
        // As wide as the menu is without it: the row pages (PagedRow), it does not widen the menu.
        // Room round the keys for a picked one's hairline and shadow, which a scroller clips (kumo,
        // 2026-11-30): padded, and as much taken back outside.
        <PagedRow className="-mx-1 -mt-1 w-0 min-w-[calc(100%+0.5rem)]" row="gap-1 px-1 pt-1 pb-2" picked={picked}>
          {host && (
            <button type="button" aria-pressed={!tab} onClick={() => setPicked("")} className={CHIP} {...ahead(intend)}>
              <MachineFace m={host} size={14} />
              <span className="max-w-32 truncate">{t("term.local")}</span>
            </button>
          )}
          {tabs.map((x) => (
            <button key={x.id} type="button" aria-pressed={tab?.id === x.id} onClick={() => setPicked(x.id)} className={CHIP}>
              {x.face}
              <span className="max-w-32 truncate">{x.name}</span>
            </button>
          ))}
        </PagedRow>
      )}
      {/* The tab picked: its own rows, or Iridium's roles with the kinds right under them. The panel as tall as what it shows,
          gliding as another tab is picked (kumo, 2026-12-03: it may change; three faces, then a
          gap, then the kinds). Its clip a little wider than its rows: a raised row's shadow at
          its edges kept. */}
      <Tall className="-mx-1.5 px-1.5">
        {tab ? (
          <div key={tab.id} className="g-stagger flex min-w-0 flex-col">
            {tab.body}
          </div>
        ) : (
          <div className="flex min-w-0 flex-col">
            {shown.map((r, i) => (
              <RoleRow
                key={r.id}
                role={r}
                at={to ? HERE : { channel: id }}
                i={i}
                off={off || !has.includes(r.agent)}
                busy={busy === `role:${r.id}`}
                add={(effort) => void add(r.agent, "", "", "", roleStart(r, { effort }), to, "", { name: r.name, face: <RoleFace role={r} size={36} /> })}
                {...waking}
              />
            ))}
            {shown.length > 0 && <div role="separator" className="mx-2.5 my-1 border-t border-(--edge)" />}
            {kinds.map((k, i) => (
              <Kind key={k} id={id} k={k} m={to} i={shown.length + i} off={off} busy={busy === (to ? `${to.id}/${k}` : k)} add={add} {...waking} />
            ))}
          </div>
        )}
      </Tall>
    </>
  );
}

/** One template's row: its face and name alone (kumo, 2026-11-25: a template, no model to pick
 *  as it is added; its model and effort are changed on the member afterwards). Pressed, it adds
 *  one as the role; pointed at, its card beside it (RolePreview), 添加 there too. In the phone's
 *  layout (Paged): pressed, its card is the panel's next page, added from there. */
function RoleRow({ role, at, i, off, busy, add, wake, setWake }: { role: Role; at: At; i: number; off: boolean; busy: boolean; add: (effort: string) => void } & Waking) {
  const pages = usePages();
  const held = useHeld();
  const asked = useQuery(choicesQ(role.agent, at)).data;
  const effort = draftEffort(asked, role.model ?? "", pickedEffort(asked, role.model ?? ""));
  const shown = effort ? picked(role, { effort }) : role;
  const addRole = () => add(effort);
  const style = { "--i": i } as CSSProperties;
  const cls = cn(ITEM, "data-disabled:opacity-40");
  const of: Fig = { key: `role:${role.id}:${role.avatar ?? ""}`, src: role.avatar || undefined, agent: role.agent };
  const fig = pointing(of);
  const row = (
    <>
      {busy ? <LoaderCircle size={16} className="animate-spin text-ink-3" /> : <RoleFace role={role} size={16} />}
      <span className="min-w-0 flex-1 truncate">{role.name}</span>
    </>
  );
  if (pages)
    return (
      <Deeper row={row} title={role.name} i={i} popup="">
        {/* Its card inside the panel's padding, its corners round as the panel's rows. */}
        <Points fig={of} />
        <div className="overflow-hidden rounded-md">
          <RolePreview role={shown} at={at} off={off} busy={busy} add={() => (addRole(), pages.pop())} wake={wake} setWake={setWake} />
        </div>
      </Deeper>
    );
  return (
    <Menu.SubmenuRoot open={held.open} onOpenChange={held.set}>
      <Menu.SubmenuTrigger disabled={off} onClick={held.press(addRole)} style={style} className={cls} {...fig} {...held.keys}>
        {row}
      </Menu.SubmenuTrigger>
      <MenuPortal>
        <Menu.Positioner className="z-50" sideOffset={4} collisionPadding={8}>
          <Menu.Popup className={cn(POPUP, CARD_POP)}>
            <RolePreview role={shown} at={at} off={off} busy={busy} add={addRole} wake={wake} setWake={setWake} />
          </Menu.Popup>
        </Menu.Positioner>
      </MenuPortal>
    </Menu.SubmenuRoot>
  );
}

/** A template as its card shows it, to be seen, not changed (kumo, 2026-11-25): its face, name,
 *  what it runs as, its persona; 添加 under them. */
export function RolePreview({ role, at, off, busy, add, wake, setWake }: { role: RoleNow; at: At; off: boolean; busy: boolean; add: () => void } & Partial<Waking>) {
  return (
    <ProfileCard
      face={<RoleFace role={role} size={56} />}
      name={role.name}
      sub={<RoleLine role={role} at={at} />}
      more={role.persona ? <p className="m-0 line-clamp-6 pt-2 text-sm leading-5 whitespace-pre-wrap text-ink-2 [overflow-wrap:anywhere]">{role.persona}</p> : undefined}
      keys={[...(wake && setWake ? [{ key: "wake", icon: <Mail size={15} />, label: wakeLabel(wake), run: () => setWake(nextWake(wake)) }] : []), { icon: busy ? <LoaderCircle size={15} className="animate-spin" /> : <Plus size={15} />, label: t("role.add"), run: add, disabled: off, solid: true }]}
    />
  );
}

/** A login another Iridium shares named as a kind of agent is that kind offered (its mark, its
 *  name); any other is a role of it. */
const farKind = (l: Login) => (AGENTS.includes(l.id as Agent) ? (l.id as Agent) : undefined);
/** Its name in the channel at first (a local agent's way): its name's letters and four hex ones. */
const farNick = (name: string) => `${name.replace(/[^\p{L}\p{N}_-]/gu, "").slice(0, 27) || "agent"}-${Math.floor(Math.random() * 0x10000).toString(16).padStart(4, "0")}`;

/** An Iridium linked, its tab in the + panel (kumo, 2026-12-05): what it shares here, its roles
 *  and then its kinds of agent, as Iridium's own are. One added runs there and is a member here
 *  as an agent of this Iridium is, any number of times, each by its own name. Its models are that
 *  Iridium's, told once it runs: set on the member afterwards. Not connected, or too old to run
 *  them for this one (App.far): its state at the head, its rows faint. */
export function FarRows({ id, app, logins, wake, setWake, done }: { id: string; app: App; logins: Login[]; done?: () => void } & Waking) {
  const shares = app.shares ?? [];
  const rows = logins.filter((l) => l.app === app.id && shares.includes(l.id) && (l.approvedAt || 0) > 0 && !isSeat(l.id));
  const roles = rows.filter((l) => !farKind(l));
  const kinds = rows.filter((l) => !!farKind(l));
  const { busy, addFar } = useAdd(id, wake, done);
  const off = !app.far || busy !== null;
  const row = (l: Login, i: number) => <FarRow key={l.id} app={app} login={l} i={i} off={off} busy={busy === `far:${app.id}/${l.id}`} add={addFar} wake={wake} setWake={setWake} />;
  return (
    <>
      {!app.far && <div className="truncate px-2.5 pt-1 pb-0.5 text-xs text-ink-3 select-none">{app.online ? t("far.old") : t("status.offline")}</div>}
      {roles.map((l, i) => row(l, i))}
      {roles.length > 0 && kinds.length > 0 && <div role="separator" className="mx-2.5 my-1 border-t border-(--edge)" />}
      {kinds.map((l, i) => row(l, roles.length + i))}
    </>
  );
}

/** One thing another Iridium shares: pressed, it is added; pointed at (or held), its card beside
 *  it, what wakes it and 添加 there, as a template's (RoleRow). In the phone's layout the card is
 *  the panel's next page. */
function FarRow({ app, login, i, off, busy, add, wake, setWake }: { app: App; login: Login; i: number; off: boolean; busy: boolean; add: ReturnType<typeof useAdd>["addFar"] } & Waking) {
  const pages = usePages();
  const held = useHeld();
  const kind = farKind(login);
  const name = kind ? agentName(kind) : login.name;
  // A kind's mark alone in a row; on its card in a disc as a role's (RoleFace).
  const face = (size: number) =>
    !kind ? (
      <Avatar src={login.avatar} name={login.name} size={size} />
    ) : size <= 20 ? (
      <Logo agent={kind} size={size} />
    ) : (
      <span className="grid shrink-0 place-items-center rounded-full bg-fill" style={{ width: size, height: size }}>
        <Logo agent={kind} size={Math.round(size * 0.64)} />
      </span>
    );
  const go = () => void add(app.id, login.id, farNick(name), face(kind ? 20 : 36));
  const style = { "--i": i } as CSSProperties;
  const row = (
    <>
      {busy ? <LoaderCircle size={16} className="animate-spin text-ink-3" /> : face(16)}
      <span className="min-w-0 flex-1 truncate">{name}</span>
    </>
  );
  const card = (add: () => void) => (
    <ProfileCard
      face={face(56)}
      name={name}
      sub={app.name}
      keys={[
        { key: "wake", icon: <Mail size={15} />, label: wakeLabel(wake), run: () => setWake(nextWake(wake)) },
        { icon: busy ? <LoaderCircle size={15} className="animate-spin" /> : <Plus size={15} />, label: t("role.add"), run: add, disabled: off, solid: true },
      ]}
    />
  );
  if (pages)
    return (
      <Deeper row={row} title={name} i={i} popup="" disabled={off}>
        <div className="overflow-hidden rounded-md">{card(() => (go(), pages.pop()))}</div>
      </Deeper>
    );
  return (
    <Menu.SubmenuRoot open={held.open} onOpenChange={held.set}>
      <Menu.SubmenuTrigger disabled={off} onClick={held.press(go)} style={style} className={cn(ITEM, "data-disabled:opacity-40")} {...held.keys}>
        {row}
      </Menu.SubmenuTrigger>
      <MenuPortal>
        <Menu.Positioner className="z-50" sideOffset={4} collisionPadding={8}>
          <Menu.Popup className={cn(POPUP, CARD_POP)}>{card(go)}</Menu.Popup>
        </Menu.Positioner>
      </MenuPortal>
    </Menu.SubmenuRoot>
  );
}

/** One kind's row: its name and the model a press of it uses. Its models open beside it, with no
 *  mark of it at the row's end (kumo, 2026-11-25); in the phone's layout (Paged), pressed, they are
 *  the panel's next page. Its models not known (KindShape): while they are asked for (the first
 *  time its agent is started and asked, kumo 2026-12-01), a press waits for them and opens them as
 *  they come, never adding it as it is; known to be none (an agent that cannot say them), the name
 *  alone and a press adds it as it is. m: added at Iridium's computer (useAdd). */
export function Kind({ id, k, m, i, off, busy, add, wake, setWake }: { id: string; k: Agent; m?: Machine; i: number; off: boolean; busy: boolean; add: ReturnType<typeof useAdd>["add"] } & Waking) {
  const pages = usePages();
  const held = useHeld();
  // Who asks its models: one who sees the channel (HERE: a channel at another computer's folder).
  const at = m ? HERE : { channel: id };
  const [p, setP] = useState<{ model: string } & Draft>({ model: "" });
  const q = useQuery(choicesQ(k, at));
  const asked = q.data;
  const shape = kindShape(asked, q.isFetching);
  // Pressed while its models were being asked for: they open as they come (or, none, it is added).
  const [wanted, setWanted] = useState(false);
  const { send } = draftDefault(asked);
  // The level set in its menu, else the one last picked for the model (each model its own).
  const level = (model: string) => p.effort ?? pickedEffort(asked, model);
  const effort = level(p.model || send);
  const plain = () => void add(k, p.model || send, draftEffort(asked, p.model || send, effort), p.preset, undefined, m, p.attach);
  useEffect(() => {
    if (!wanted || shape === "asking") return;
    setWanted(false);
    if (shape === "models") {
      if (!pages) held.set(true);
    } else if (!off) plain();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wanted, shape]);
  const row = (
    <>
      {busy || wanted ? <LoaderCircle size={16} className="animate-spin text-ink-3" /> : <Logo agent={k} size={16} />}
      <span className="min-w-0 flex-1 truncate">{draftName(k, asked)}</span>
    </>
  );
  const style = { "--i": i } as CSSProperties;
  const cls = cn(ITEM, "data-disabled:opacity-40");
  const pick = (x: Draft) => {
    if (x.model !== undefined) {
      void add(k, x.model, draftEffort(asked, x.model, x.effort ?? level(x.model)), p.preset, undefined, m, p.attach);
      return;
    }
    setP({ ...p, ...x });
  };
  const of: Fig = { key: `kind:${k}`, agent: k };
  const fig = pointing(of);
  if (pages && shape !== "plain")
    return (
      <Deeper row={row} title={agentName(k)} i={i} popup="" disabled={off} opened={wanted && shape === "models"} wait={shape === "asking" ? () => setWanted(true) : undefined}>
        <Points fig={of} />
        <KindPage k={k} at={at} add={(model, eff, preset, attach) => (void add(k, model || send, draftEffort(asked, model || send, eff), preset, undefined, m, attach), pages.pop())} off={off} wake={wake} setWake={setWake} />
      </Deeper>
    );
  if (shape === "plain")
    return (
      <Menu.Item closeOnClick={false} disabled={off} onClick={plain} style={style} className={cls} {...fig}>
        {row}
      </Menu.Item>
    );
  if (shape === "asking")
    return (
      <Menu.Item closeOnClick={false} disabled={off} onClick={() => setWanted(true)} style={style} className={cls} {...fig}>
        {row}
      </Menu.Item>
    );
  return (
    <Menu.SubmenuRoot open={held.open} onOpenChange={held.set}>
      <Menu.SubmenuTrigger disabled={off} onClick={held.press(plain)} style={style} className={cls} {...fig} {...held.keys}>
        {row}
      </Menu.SubmenuTrigger>
      <MenuPortal>
        <Menu.Positioner className="z-50" sideOffset={4} collisionPadding={8}>
          <Menu.Popup className={cn(POPUP, "flex max-h-[min(560px,var(--available-height))] w-[min(300px,calc(100vw-16px))] flex-col p-1.5")}>
            <DraftModels agent={k} at={at} model={p.model} effort={effort} preset={p.preset} attach={p.attach ?? ""} set={pick} />
            <AddFoot add={plain} off={off} wake={wake} setWake={setWake} />
          </Menu.Popup>
        </Menu.Positioner>
      </MenuPortal>
    </Menu.SubmenuRoot>
  );
}

/** What a kind's row is (Kind): its models known, a menu of them (models); being asked for, with
 *  none known yet, a row whose press waits for them (asking); none, the name alone, a press
 *  adding it as it is (plain). */
export function kindShape(asked: AgentChoices | undefined, fetching: boolean): "models" | "asking" | "plain" {
  if (asked?.models.length) return "models";
  return fetching ? "asking" : "plain";
}

/** A kind's models as the panel's page (the phone's layout: no menu beside the row): one picked
 *  adds it with that one (add), the effort set first. */
function KindPage({ k, at, add, off, wake, setWake }: { k: Agent; at: At; add: (model: string, effort: string, preset?: string, attach?: string) => void; off: boolean } & Waking) {
  const asked = useQuery(choicesQ(k, at)).data;
  const [p, setP] = useState<{ model: string } & Draft>({ model: "" });
  const level = (model: string) => p.effort ?? pickedEffort(asked, model);
  const effort = level(p.model);
  const pick = (x: Draft) => {
    if (x.model !== undefined) {
      add(x.model, x.effort ?? level(x.model), p.preset, p.attach);
      return;
    }
    setP({ ...p, ...x });
  };
  return (
    <>
      <DraftModels agent={k} at={at} model={p.model} effort={effort} preset={p.preset} attach={p.attach ?? ""} set={pick} />
      <AddFoot add={() => add(p.model, effort, p.preset, p.attach)} off={off} wake={wake} setWake={setWake} />
    </>
  );
}

type Waking = { wake: Wake; setWake: (w: Wake) => void };
const nextWake = (w: Wake) => WAKES[(WAKES.indexOf(w) + 1) % WAKES.length]!;
/** "唤醒：仅 @ 时" (kumo, 2026-11-25: a colon after 唤醒). */
const wakeLabel = (w: Wake) => t("wake.label", { w: t(`wake.${w}`) });

/** Under a kind's models (kumo, 2026-11-25): what wakes the one added, a press going on to the
 *  next, and at the right 添加, solid, with the model it would use as it is. */
function AddFoot({ add, off, wake, setWake }: { add: () => void; off: boolean } & Waking) {
  return (
    <>
      <div role="separator" className="mx-2.5 my-1 shrink-0 border-t border-(--edge)" />
      <div className="flex shrink-0 gap-1">
        <Menu.Item closeOnClick={false} onClick={() => setWake(nextWake(wake))} aria-label={wakeLabel(wake)} className={cn(ITEM, "min-w-0 flex-1")}>
          <Mail size={15} className="shrink-0 text-ink-2" />
          <span key={wake} className="g-fade truncate">{wakeLabel(wake)}</span>
        </Menu.Item>
        <Menu.Item closeOnClick={false} disabled={off} onClick={add} className={cn(ITEM, "min-w-0 shrink-0 justify-center bg-ink px-3.5 text-paper data-disabled:opacity-40 data-highlighted:bg-ink/85 data-popup-open:bg-ink")}>
          <Plus size={15} />
          <span className="truncate">{t("role.add")}</span>
        </Menu.Item>
      </div>
    </>
  );
}
