import { ProtocolError, TppError } from '../../core';
import { PlatformError } from '../../platform/types';
import { ErrorCode } from '../../protocol/gen/tpp/v1/error';
import { describeError, UserError } from '../i18n/errors';

test('a relay error reads as a sentence, never as its code or in the relay’s words', () => {
  const codes = Object.values(ErrorCode).filter((c): c is ErrorCode => typeof c === 'number');
  // 9999 stands for a code a newer relay knows and this build does not.
  for (const code of [...codes, 9999 as ErrorCode]) {
    const text = describeError(new ProtocolError(code, 'detail for a developer'));
    expect(text).toMatch(/\.$/);
    expect(text).not.toMatch(/ERROR_CODE_|relay error|detail for a developer|^errors\./);
  }
  expect(describeError(new ProtocolError(ErrorCode.ERROR_CODE_TOKEN_EXPIRED, 'x'))).toMatch(/expired/);
});

test.each([
  ['disconnected', 'The connection to the relay failed. Try again shortly.'],
  ['closed', 'The connection to the relay failed. Try again shortly.'],
  ['join-cancelled', 'Joining was cancelled.'],
  ['client-outdated', 'The relay needs a newer version of this app. Update TwoPlacePaste to keep syncing.'],
  ['code-from-newer-app', 'This code was made by a newer version of TwoPlacePaste. Update this app to use it.'],
  ['unknown-group', 'That group is no longer on this device.'],
] as const)('a %s failure has a text of its own', (kind, want) => {
  // Its message can quote the relay's close reason, which is for a log.
  expect(describeError(new TppError(kind, 'write queue overflow'))).toBe(want);
});

test('a reason says more than its kind', () => {
  const plain = describeError(new TppError('join-rejected', 'x'));
  const closed = describeError(new TppError('join-rejected', 'x', { reason: 'pairing-closed' }));
  expect(plain).toBe('The device did not join the group.');
  expect(closed).toBe('That pairing is no longer open. Show a new code.');
});

test('what the platform refused is worded from its code, wherever it was noticed', () => {
  const want = 'No app on this device can open that type of file.';
  expect(describeError(new PlatformError('tpp_no_app_open', 'x'))).toBe(want);
  // A native module's rejection is a plain Error with a code.
  expect(describeError(Object.assign(new Error('x'), { code: 'tpp_no_app_open' }))).toBe(want);
});

test('a text of the app’s own is shown as it is, and anything else in a frame', () => {
  expect(describeError(new UserError('Already worded.'))).toBe('Already worded.');
  expect(describeError(new TppError('invalid', 'the group key is short'))).toBe(
    'Something went wrong: the group key is short',
  );
  expect(describeError(Object.assign(new Error('disk full'), { code: 'tpp_files' }))).toBe(
    'Something went wrong: disk full',
  );
  expect(describeError('gone')).toBe('Something went wrong: gone');
});
