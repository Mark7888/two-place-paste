/**
 * The pairing code a tpp:// link opened this page with (SPEC §6a).
 *
 * The service puts it in the fragment, named after the kind of code it is
 * (internal/applink): #invite= from a device in a group, #offer= from one that
 * wants into a group, #pair= for a code this build cannot read. It is taken
 * out of the address bar once read, like the token.
 *
 * Any page can open such a link, so a code from one is only ever filled in.
 * Using it takes a click here.
 */
export interface LinkedCode {
  kind: "invite" | "offer" | "pair";
  code: string;
}

const FRAGMENT = /^#(invite|offer|pair)=([A-Za-z0-9_-]+)$/;

function readLinkedCode(): LinkedCode | null {
  const match = FRAGMENT.exec(window.location.hash);
  if (!match) return null;
  window.history.replaceState({}, "", window.location.pathname + window.location.search);
  return { kind: match[1] as LinkedCode["kind"], code: match[2] };
}

export const linkedCode = readLinkedCode();
