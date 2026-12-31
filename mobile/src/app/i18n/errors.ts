/**
 * Errors in the user's words (docs/internal/plans/localization.md, D11).
 *
 * The core's errors say what happened as a kind, a reason or the relay's code,
 * with an English message for a developer. This is where they become a text.
 * Nothing here ever shows the relay's own message, nor a cause chain.
 */

import { t } from 'i18next';

import {
  isClientOutdated,
  isJoinTurnedDown,
  isQuotaExceeded,
  isRevisionConflict,
  isStoreDisabled,
  isTooLarge,
  ProtocolError,
  TppError,
  type TppErrorKind,
  type TppErrorReason,
} from '../../core';
import { PlatformError, type PlatformErrorCode } from '../../platform/types';
import { ErrorCode } from '../../protocol/gen/tpp/v1/error';

/** UserError is a refusal the app itself words: its message is already a text for the user, from the catalog. */
export class UserError extends Error {
  constructor(text: string, options?: { cause?: unknown }) {
    super(text, options);
    this.name = 'UserError';
  }
}

/** kinds words every kind of local failure but `invalid`, which says too little without a reason. */
const kinds = {
  'no-group': 'errors.noGroup',
  'no-entry': 'errors.noEntry',
  'stale-entry': 'errors.staleEntry',
  'epoch-ahead': 'errors.epochAhead',
  revoked: 'errors.revoked',
  'group-deleted': 'errors.groupDeleted',
  'client-outdated': 'errors.clientOutdated',
  'relay-outdated': 'errors.relayOutdated',
  'code-from-newer-app': 'errors.newerCode',
  // The message can quote the relay's close reason, or name a protocol
  // message: both are for a log.
  disconnected: 'errors.disconnected',
  closed: 'errors.disconnected',
  'too-large': 'errors.tooLarge',
  'store-unreadable': 'errors.storeUnreadable',
  'unknown-group': 'errors.unknownGroup',
  'known-group': 'errors.knownGroup',
  'parked-unreadable': 'errors.parkedUnreadable',
  'unverified-key': 'errors.unverifiedKey',
  'join-rejected': 'errors.joinRejected',
  'join-cancelled': 'errors.joinCancelled',
} as const satisfies Record<Exclude<TppErrorKind, 'invalid'>, string>;

const reasons = {
  'relay-address': 'errors.reason.relayAddress',
  'address-scheme': 'errors.reason.addressScheme',
  'address-credentials': 'errors.reason.addressCredentials',
  'creation-link': 'errors.reason.creationLink',
  'not-a-code': 'errors.reason.notACode',
  'code-is-invitation': 'errors.reason.codeIsInvitation',
  'code-is-offer': 'errors.reason.codeIsOffer',
  'other-relay': 'errors.reason.otherRelay',
  'already-in-group': 'errors.reason.alreadyInGroup',
  'already-done': 'errors.reason.alreadyDone',
  'device-gone': 'errors.reason.deviceGone',
  'item-details': 'errors.reason.itemDetails',
  'saved-state': 'errors.reason.savedState',
  'pairing-closed': 'errors.reason.pairingClosed',
  'handover-failed': 'errors.reason.handoverFailed',
  'rejection-unsent': 'errors.reason.rejectionUnsent',
} as const satisfies Record<TppErrorReason, string>;

/** codes words the relay's error codes that no `is…` helper of the core covers. */
const codes = {
  [ErrorCode.ERROR_CODE_TOKEN_EXPIRED]: 'errors.relay.tokenExpired',
  [ErrorCode.ERROR_CODE_TOKEN_CONSUMED]: 'errors.relay.tokenUsed',
  [ErrorCode.ERROR_CODE_EPOCH_CONFLICT]: 'errors.relay.epochConflict',
  [ErrorCode.ERROR_CODE_RATE_LIMITED]: 'errors.relay.rateLimited',
  [ErrorCode.ERROR_CODE_NOT_FOUND]: 'errors.relay.notFound',
  [ErrorCode.ERROR_CODE_UNAUTHENTICATED]: 'errors.revoked',
  [ErrorCode.ERROR_CODE_PERMISSION_DENIED]: 'errors.relay.notAllowed',
  [ErrorCode.ERROR_CODE_INVALID_ARGUMENT]: 'errors.relay.badRequest',
  [ErrorCode.ERROR_CODE_UNSUPPORTED_MESSAGE]: 'errors.relayOutdated',
  [ErrorCode.ERROR_CODE_INTERNAL]: 'errors.relay.internal',
} as const;

const platformCodes = {
  tpp_no_app_open: 'errors.noAppToOpen',
  tpp_no_app_share: 'errors.noAppToShare',
  tpp_storage_denied: 'errors.storageDenied',
} as const satisfies Record<PlatformErrorCode, string>;

/** describeError renders an error for a status line, a notice or a toast. */
export function describeError(err: unknown): string {
  if (err instanceof UserError) {
    return err.message;
  }
  // These come first because a refusal can reach the app either as a kind or
  // as the relay's code, and is the same thing to the user.
  if (isTooLarge(err)) {
    return t('errors.tooLarge');
  }
  if (isQuotaExceeded(err)) {
    return t('errors.relay.storageFull');
  }
  if (isStoreDisabled(err)) {
    return t('errors.relay.storeOff');
  }
  if (isRevisionConflict(err)) {
    return t('errors.relay.editedElsewhere');
  }
  if (isClientOutdated(err)) {
    return t('errors.clientOutdated');
  }
  if (isJoinTurnedDown(err)) {
    return t('errors.relay.turnedDown');
  }
  if (err instanceof ProtocolError) {
    // A code newer than this build has no text of its own.
    return t(codes[err.code as keyof typeof codes] ?? 'errors.relay.unknown');
  }
  if (err instanceof TppError) {
    if (err.reason !== undefined) {
      return t(reasons[err.reason]);
    }
    if (err.kind !== 'invalid') {
      return t(kinds[err.kind]);
    }
  }
  const platform = platformCodeOf(err);
  if (platform !== undefined) {
    return t(platformCodes[platform]);
  }
  // What is left is nothing the user can act on: a file system's error, or an
  // answer that broke the protocol. The detail is this device's own words,
  // in English, inside a frame that is not.
  return t('errors.unexpected', { detail: err instanceof Error ? err.message : String(err) });
}

/** platformCodeOf reads the code of a platform failure the user can act on, thrown here or rejected by a native module. */
function platformCodeOf(err: unknown): PlatformErrorCode | undefined {
  const code = err instanceof PlatformError ? err.code : (err as { code?: unknown } | null | undefined)?.code;
  return typeof code === 'string' && Object.keys(platformCodes).includes(code) ? (code as PlatformErrorCode) : undefined;
}
