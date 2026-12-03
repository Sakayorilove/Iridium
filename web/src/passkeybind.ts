// A passkey bound on this device from the login's own page (docs/web.md "通行密钥"): the server's
// creation options, navigator.credentials.create, its answer back. A non-guest login, or a guest
// allowed to bind itself.
import { api } from "./api/client";

const toBuf = (s: string) => {
  const b = atob(s.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(s.length / 4) * 4, "="));
  return Uint8Array.from(b, (c) => c.charCodeAt(0)).buffer;
};
const b64u = (buf: ArrayBuffer) => {
  let s = "";
  for (const c of new Uint8Array(buf)) s += String.fromCharCode(c);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
};

type Options = { publicKey?: Record<string, unknown> } & Record<string, unknown>;

/** Binds a new passkey of this device to login; throws what went wrong (a DOMException's name for
 *  the browser's refusals). */
export async function bindPasskeyHere(login: string) {
  if (!window.PublicKeyCredential) throw new Error("NotSupportedError");
  const c = await api.passkeyOptions(login);
  const o = ((c.options as Options).publicKey ?? c.options) as Record<string, unknown> & { challenge: string; user: { id: string }; excludeCredentials?: { id: string }[] };
  const publicKey = {
    ...o,
    challenge: toBuf(o.challenge),
    user: { ...o.user, id: toBuf(o.user.id) },
    excludeCredentials: o.excludeCredentials?.map((x) => ({ ...x, id: toBuf(x.id) })),
  } as unknown as PublicKeyCredentialCreationOptions;
  const cred = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null;
  if (!cred) throw new Error("NotAllowedError");
  const r = cred.response as AuthenticatorAttestationResponse;
  const response = {
    id: cred.id,
    rawId: b64u(cred.rawId),
    type: cred.type,
    clientExtensionResults: cred.getClientExtensionResults?.() ?? {},
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    response: { clientDataJSON: b64u(r.clientDataJSON), attestationObject: b64u(r.attestationObject), transports: r.getTransports?.() ?? [] },
  };
  await api.bindPasskey(login, { flow: c.flow, response });
}
