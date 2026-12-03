// A login's devices (设备登录) and its authenticator (身份验证器), on its identity page
// (manage.tsx LoginDetail): docs/web.md "设备". Each device a row as the sidebar's: what it is,
// how it came, when, where; 锁定 ends it at once. 签发链接 (a non-guest) logs in one more.
// The authenticator bound here by the login itself: a QR code and its key, shown once, confirmed by
// one code.
import { useQueryClient } from "@tanstack/react-query";
import { KeyRound, Link2, LockOpen, Trash2 } from "lucide-react";
import { useState } from "react";
import { api } from "./api/client";
import { useQuery } from "./api/query";
import type { Devices, DeviceLogin, AuthenticatorSetup, Login } from "./api/types.gen";
import { clock, DEVICE_MARKS, revoke } from "./apps";
import { MainKey } from "./card";
import { manages, useMe } from "./data";
import { t, useLang } from "./i18n";
import { showSecret, useSecret } from "./secrets";
import { errText, toast } from "./toast";
import { ago, CopyKey, SureKey, IconKey } from "./ui";
import { AddItemRow, Disc, ItemRow } from "./itemrow";

/** A login's devices, asked for ahead by whatever shows their count (its identity page). */
export const devicesQ = (id: string) => ({ queryKey: ["devices", id], queryFn: () => api.devices(id) });

const day = (ms: number) => {
  const d = new Date(ms);
  return `${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};

const region = (code: string, lang: string) => {
  try {
    return new Intl.DisplayNames([lang === "zh" ? "zh-CN" : "en"], { type: "region" }).of(code) ?? code;
  } catch {
    return code;
  }
};

function useChanged(id: string) {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: ["devices", id] });
    void qc.invalidateQueries({ queryKey: ["apps"] });
  };
}

/** The devices' line's value: how many are logged in now. */
export function DevicesCount({ login }: { login: Login }) {
  const d = useQuery(devicesQ(login.id)).data;
  const n = d?.devices.filter((x) => !x.expired).length ?? login.sessions ?? 0;
  return <>{t("devices.count", { n })}</>;
}

/** Its devices, newest first; the links issued for it not used yet; 签发链接 for a non-guest. */
export function DevicesFold({ login }: { login: Login }) {
  useLang();
  const me = useMe().data;
  const full = manages(me);
  const q = useQuery(devicesQ(login.id));
  const changed = useChanged(login.id);
  const qc = useQueryClient();
  const at = `devices:${login.id}`;
  // The link just issued, kept in this page alone (the server keeps none): its row's copy key.
  const secret = useSecret();
  const just = secret && "invite" in secret && secret.at === at ? secret.invite : null;
  const issue = async () => {
    try {
      showSecret({ invite: await api.issue(login.id), passkey: true, at });
      changed();
    } catch (e) {
      toast(t("devices.issue"), { error: true, description: errText(e) });
    }
  };
  return (
    <div className="flex flex-col">
      {q.isError && <p className="m-0 text-sm text-ink-3">{errText(q.error)}</p>}
      {q.data?.devices.map((d) => <DeviceRow key={d.id} login={login.id} d={d} full={full} changed={changed} />)}
      {q.data?.links.map((l) => (
        <ItemRow
          key={l.id}
          id={`link:${l.id}`}
          face={<Disc faint><Link2 size={18} /></Disc>}
          name={<span className="truncate text-ink-2">{t("devices.waiting")}</span>}
          line={t("term.until", { time: clock(l.expiresAt) })}
          end={
            // An issued link is a row of the list, its copy key at the right while this page has
            // it, not a card over the list (kumo, 2026-12-02).
            <span className="flex items-center gap-0.5">
              {just?.id === l.id && <CopyKey text={just.url} />}
              <SureKey label={t("term.revoke")} sure={t("term.revokeSure")} run={() => void revoke(qc, l.id, "").then(changed)}>
                <Trash2 size={14} />
              </SureKey>
            </span>
          }
        />
      ))}
      {/* 添加设备: the new device's code typed on the gate's page (/_ir/app), not a QR code scanned
          (kumo, 2026-12-02: a computer's browser cannot scan). One's own login alone. */}
      {login.id === me?.login && <AddItemRow id={`add:${login.id}`} label={t("devices.add")} onClick={() => location.assign("/_ir/app")} />}
      {full && <AddItemRow id={`issue:${login.id}`} label={t("devices.issue")} onClick={() => void issue()} />}
    </div>
  );
}

function DeviceRow({ login, d, full, changed }: { login: string; d: DeviceLogin; full: boolean; changed: () => void }) {
  const lang = useLang();
  const Mark = DEVICE_MARKS[d.device ?? "computer"] ?? DEVICE_MARKS.computer;
  const lock = async () => {
    try {
      await api.lockDevice(login, d.id);
      toast(t("devices.locked"));
      changed();
    } catch (e) {
      toast(t("devices.lock"), { error: true, description: errText(e) });
    }
  };
  const unlock = async () => {
    try {
      await api.unlockDevice(login, d.id);
      changed();
    } catch (e) {
      toast(t("devices.unlock"), { error: true, description: errText(e) });
    }
  };
  const left = Math.ceil((d.expiresAt - Date.now()) / 86_400_000);
  const state = d.renewLockedUntil ? t("devices.renewLocked") : d.expired ? t("devices.expired") : !d.bound && !d.legacy ? t("devices.unbound") : left <= 7 ? t("devices.left", { n: left }) : "";
  const sub = [t(`devices.via.${d.via || "old"}` as "devices.via.issue"), day(d.createdAt), ago(d.lastSeenAt), d.place ? region(d.place, lang) : "", state].filter(Boolean).join("  ");
  return (
    <ItemRow
      id={d.id}
      faded={d.expired}
      face={<Disc><Mark size={18} /></Disc>}
      name={
        <>
          <span className="truncate">{d.platform || t("devices.unknown")}</span>
          {d.current && <span className="shrink-0 text-xs text-ink-3">{t("term.this")}</span>}
        </>
      }
      line={sub}
      end={
        <span className="flex items-center gap-0.5">
          {full && d.renewLockedUntil ? (
            <IconKey label={t("devices.unlock")} onClick={() => void unlock()}>
              <LockOpen size={14} />
            </IconKey>
          ) : null}
          {/* 删除: its login ends now, its row goes (kumo, 2026-12-02: a lock read as not deleting). */}
          <SureKey label={t("devices.lock")} sure={t("devices.lockSure")} run={() => void lock()}>
            <Trash2 size={14} />
          </SureKey>
        </span>
      }
    />
  );
}

/** The authenticator's line's value. */
export function AuthenticatorState({ login }: { login: Login }) {
  const d = useQuery(devicesQ(login.id)).data;
  const on = d ? d.authenticator : !!login.authenticator;
  return on ? <>{t("auth.on")}</> : <span className="text-ink-3">{t("auth.off")}</span>;
}

/** The authenticator: when bound, 重设 and 移除; not, 绑定 (the login itself, allowed to). */
export function AuthenticatorFold({ login }: { login: Login }) {
  useLang();
  const d: Devices | undefined = useQuery(devicesQ(login.id)).data;
  const changed = useChanged(login.id);
  const [setup, setSetup] = useState<AuthenticatorSetup | null>(null);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const begin = async () => {
    try {
      setSetup(await api.beginAuthenticator(login.id));
      setCode("");
    } catch (e) {
      toast(t("auth.bind"), { error: true, description: errText(e) });
    }
  };
  const confirm = async () => {
    setBusy(true);
    try {
      await api.confirmAuthenticator(login.id, code);
      setSetup(null);
      toast(t("auth.done"));
      changed();
    } catch (e) {
      toast(t("auth.bad"), { error: true, description: errText(e) });
      setCode("");
    } finally {
      setBusy(false);
    }
  };
  const remove = async () => {
    try {
      await api.removeAuthenticator(login.id);
      changed();
    } catch (e) {
      toast(t("auth.remove"), { error: true, description: errText(e) });
    }
  };
  if (!d) return null;
  return (
    <div className="flex flex-col pb-1">
      {d.authenticator && !setup && (
        <ItemRow
          id={`auth:${login.id}`}
          face={<Disc><KeyRound size={18} /></Disc>}
          name={<span className="truncate">{t("auth.title")}</span>}
          line={t("auth.since", { date: day(d.authenticatorAt ?? 0) })}
          end={
            <span className="flex items-center gap-0.5">
              {d.mayBind && (
                <button type="button" onClick={() => void begin()} className="g-press rounded-md px-2 py-1 text-sm text-ink-2 hover:g-picked">
                  {t("auth.reset")}
                </button>
              )}
              <SureKey label={t("auth.remove")} sure={t("term.revokeSure")} run={() => void remove()}>
                <Trash2 size={14} />
              </SureKey>
            </span>
          }
        />
      )}
      {!d.authenticator && !setup && d.mayBind && <AddItemRow id={`bind:${login.id}`} label={t("auth.bind")} onClick={() => void begin()} />}
      {setup && (
        <form
          className="g-fade flex flex-col gap-3 py-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (/^\d{6}$/.test(code)) void confirm();
          }}
        >
          <div className="flex flex-col items-start gap-3 @sm:flex-row">
            {setup.qr && <img src={setup.qr} alt={t("auth.title")} width={132} height={132} className="shrink-0 rounded-md bg-white p-1.5 [image-rendering:pixelated]" />}
            <div className="flex w-full min-w-0 flex-col gap-2">
              <div className="flex items-center gap-1.5 rounded-md bg-fill px-2.5 py-2">
                <code data-secret className="no-bar min-w-0 flex-1 overflow-x-auto font-mono text-xs leading-5 whitespace-nowrap text-ink select-all">
                  {setup.secret.replace(/(.{4})/g, "$1 ").trim()}
                </code>
                <CopyKey text={setup.secret} />
              </div>
              <a href={setup.uri} className="text-xs text-ink-2 underline-offset-2 hover:underline">
                {t("auth.open")}
              </a>
              <div className="flex items-center gap-2">
                <input
                  value={code}
                  onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  placeholder={t("auth.codePh")}
                  aria-label={t("auth.codePh")}
                  className="no-ring h-9 w-32 min-w-0 rounded-md bg-fill px-2.5 text-center font-mono text-sm tracking-widest placeholder:font-sans placeholder:tracking-normal placeholder:text-ink-3"
                />
                <MainKey type="submit" busy={busy} disabled={!/^\d{6}$/.test(code)}>
                  {t("auth.confirm")}
                </MainKey>
              </div>
            </div>
          </div>
        </form>
      )}
    </div>
  );
}
