/**
 * The conditions a caller branches on (docs/internal/conventions.md §1, §11: wrap with
 * context, preserve the cause).
 *
 * Nothing here ever carries plaintext, a key or a token in its message: an
 * error reaches a log and a crash reporter (spec/crypto.md §10).
 */

import { ErrorCode } from '../../protocol/gen/tpp/v1/error';

/** TppErrorKind names the local conditions a UI reacts to differently. */
export type TppErrorKind =
  /** This device is not in a group yet: create one or pair first. */
  | 'no-group'
  /** The group has no unexpired entry. Not a failure — a newly paired device starts empty. */
  | 'no-entry'
  /**
   * The latest entry predates this client's epoch. Per spec/crypto.md §7 it is
   * skipped silently: no error to the user, no retry, no keeping the old key.
   */
  | 'stale-entry'
  /** The entry is newer than this client's epoch: it is behind a rekey and its wrapped key has not arrived. */
  | 'epoch-ahead'
  /** The relay no longer knows this device: it was revoked while away (SPEC §3.3 step 5). */
  | 'revoked'
  /** The server admin deleted this device's group. Like 'revoked', nothing more can be done in it. */
  | 'group-deleted'
  /**
   * The relay refused this build at the upgrade for its age (SPEC §5.3). Not
   * a revocation: the device's record and keys are untouched, and an updated
   * app connects as before.
   */
  | 'client-outdated'
  /** The relay lacks something this build needs for what was asked. Only its operator can update it. */
  | 'relay-outdated'
  /** A pairing code was made by a newer version of the app, in a form this build cannot read. */
  | 'code-from-newer-app'
  /** The connection is gone. */
  | 'disconnected'
  /** The client was closed. */
  | 'closed'
  /** A malformed or unusable value — a pairing code that is not one, a server URL that is not a URL. */
  | 'invalid'
  /** The entry is larger than the relay accepts; refused here, before any upload. */
  | 'too-large'
  /**
   * A store item's keys, metadata or blob did not open: a missing link,
   * tampering or corruption. It is reported, never silently dropped.
   */
  | 'store-unreadable'
  /** A ref names no group set aside: it was removed, or switched to, a moment ago. */
  | 'unknown-group'
  /**
   * The groups set aside could not be read — a newer build's record, or a
   * damaged one. They are left as they are, so nothing that changes them runs.
   */
  | 'parked-unreadable'
  /**
   * The relay offered a group key for a new epoch that does not chain back,
   * through the store links, to the key this device holds (spec/crypto.md
   * §7.1). It was not installed.
   */
  | 'unverified-key'
  /** A device asking to join was turned down, or handing it the key failed. */
  | 'join-rejected'
  /** This device gave up waiting to join (Client.cancelJoin). */
  | 'join-cancelled';

/** TppError is a local failure with a kind a caller can switch on. */
export class TppError extends Error {
  readonly kind: TppErrorKind;

  constructor(kind: TppErrorKind, message: string, options?: { cause?: unknown }) {
    super(message, options);
    this.name = 'TppError';
    this.kind = kind;
  }
}

/** ProtocolError is an Error frame from the relay. Callers branch on `code`, never on `message` (SPEC §5.1). */
export class ProtocolError extends Error {
  readonly code: ErrorCode;

  constructor(code: ErrorCode, message: string) {
    super(`relay error ${ErrorCode[code] ?? code}: ${message}`);
    this.name = 'ProtocolError';
    this.code = code;
  }
}

/** isKind reports whether an error is a local failure of one kind. */
export function isKind(err: unknown, kind: TppErrorKind): boolean {
  return err instanceof TppError && err.kind === kind;
}

/** isCode reports whether an error is a relay error with one code. */
export function isCode(err: unknown, code: ErrorCode): boolean {
  return err instanceof ProtocolError && err.code === code;
}

/**
 * isEpochConflict means another device rekeyed first, or an entry was sealed
 * under an epoch the group has moved past: refetch and retry (SPEC §3.3 step 4).
 */
export function isEpochConflict(err: unknown): boolean {
  return isCode(err, ErrorCode.ERROR_CODE_EPOCH_CONFLICT);
}

/**
 * isTooLarge means the ciphertext exceeded the per-entry cap, or is larger than
 * the relay's storage limit on its own (SPEC §4.3).
 */
export function isTooLarge(err: unknown): boolean {
  return isCode(err, ErrorCode.ERROR_CODE_TOO_LARGE) || isKind(err, 'too-large');
}

/**
 * isQuotaExceeded means the relay's storage is full and evicting older entries
 * could not make room. Retry later.
 */
export function isQuotaExceeded(err: unknown): boolean {
  return isCode(err, ErrorCode.ERROR_CODE_QUOTA_EXCEEDED);
}

/** isStoreDisabled means the admin has the group's store off, or it is being emptied. */
export function isStoreDisabled(err: unknown): boolean {
  return isCode(err, ErrorCode.ERROR_CODE_STORE_DISABLED);
}

/** isRevisionConflict means another device edited a store item first; nothing was overwritten. */
export function isRevisionConflict(err: unknown): boolean {
  return isCode(err, ErrorCode.ERROR_CODE_REVISION_CONFLICT);
}

/**
 * isClientOutdated means the relay needs a newer version of this app: it
 * refused the connection for its age, or refused one request this build may
 * no longer make (SPEC §5.3). Either way the user updates the app.
 */
export function isClientOutdated(err: unknown): boolean {
  return isKind(err, 'client-outdated') || isCode(err, ErrorCode.ERROR_CODE_CLIENT_OUTDATED);
}

/**
 * isJoinTurnedDown means the device that showed the pairing code turned this
 * device's join down (SPEC §3.2 step 4). The code is spent.
 */
export function isJoinTurnedDown(err: unknown): boolean {
  return isCode(err, ErrorCode.ERROR_CODE_JOIN_REJECTED);
}

/** relaySentences word the relay's remaining error codes for a person. */
const relaySentences: Partial<Record<ErrorCode, string>> = {
  [ErrorCode.ERROR_CODE_TOKEN_EXPIRED]: 'That code has expired. Show a new one on the other device.',
  [ErrorCode.ERROR_CODE_TOKEN_CONSUMED]: 'That code has already been used. Show a new one on the other device.',
  [ErrorCode.ERROR_CODE_EPOCH_CONFLICT]: 'Another device changed the group key first. Try again.',
  [ErrorCode.ERROR_CODE_RATE_LIMITED]: 'The relay is busy. Try again shortly.',
  [ErrorCode.ERROR_CODE_NOT_FOUND]: 'The relay has no such record.',
  [ErrorCode.ERROR_CODE_UNAUTHENTICATED]: 'The relay no longer knows this device.',
  [ErrorCode.ERROR_CODE_PERMISSION_DENIED]: 'The relay does not allow this device to do that.',
  [ErrorCode.ERROR_CODE_INVALID_ARGUMENT]: 'The relay could not use that request.',
  [ErrorCode.ERROR_CODE_UNSUPPORTED_MESSAGE]: 'The relay is too old for this. Ask its operator to update it.',
  [ErrorCode.ERROR_CODE_INTERNAL]: 'The relay had a problem. Try again shortly.',
};

/** describe renders an error for the one-line status a screen shows. It never renders a cause chain into the UI. */
export function describe(err: unknown): string {
  // The two storage refusals get a sentence a person can act on; the relay's
  // own message is written for a developer.
  if (isTooLarge(err)) {
    return 'That is larger than the relay accepts.';
  }
  if (isQuotaExceeded(err)) {
    return 'The relay’s storage is full right now; try again shortly.';
  }
  if (isStoreDisabled(err)) {
    return 'The store is turned off for this group.';
  }
  if (isRevisionConflict(err)) {
    return 'Another device edited this item first.';
  }
  if (isClientOutdated(err)) {
    return 'The relay needs a newer version of this app. Update TwoPlacePaste to keep syncing.';
  }
  if (isKind(err, 'relay-outdated')) {
    return 'The relay is too old for this. Ask its operator to update it.';
  }
  if (isKind(err, 'join-cancelled')) {
    return 'Joining was cancelled.';
  }
  if (isJoinTurnedDown(err)) {
    return 'The other device turned this join down. Show a new code there to try again.';
  }
  if (isKind(err, 'code-from-newer-app')) {
    return 'This code was made by a newer version of TwoPlacePaste. Update this app to use it.';
  }
  if (err instanceof ProtocolError) {
    // The relay's own message is written for a developer; these are the
    // sentences a person reads, as the desktop app words them.
    // A code newer than this build has none of its own.
    return relaySentences[err.code] ?? 'The relay could not complete that request. Try again shortly.';
  }
  if (isKind(err, 'disconnected')) {
    // The message can quote the relay's close reason, or name a protocol
    // message: both are for a log.
    return 'The connection to the relay failed. Try again shortly.';
  }
  if (err instanceof Error) {
    return err.message;
  }
  return String(err);
}
