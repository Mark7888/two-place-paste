/** What the demo's simulated devices are called, copy and save, in the app's language. */

import { t } from 'i18next';

import type { DemoTexts } from '../../core';

/** demoTexts reads the texts once, when a demo starts: what a device has copied does not change language afterwards. */
export function demoTexts(): DemoTexts {
  const laptop = t('demo.laptop');
  return {
    group: t('demo.group'),
    laptop,
    tablet: t('demo.tablet'),
    phone: (n) => (n === 1 ? t('demo.phone') : t('demo.phoneNumbered', { n })),
    welcome: t('demo.welcome', { laptop }),
    lines: [
      t('demo.meeting'),
      'https://example.com/recipes/lemon-cake',
      t('demo.order'),
      t('demo.plants'),
      t('demo.pangram'),
      t('demo.flight'),
    ],
    shopping: t('demo.shopping'),
    wifi: {
      body: t('demo.wifi.body'),
      name: t('demo.wifi.name'),
      description: t('demo.wifi.description'),
      tag: t('demo.wifi.tag'),
    },
    picture: {
      name: t('demo.picture.name'),
      description: t('demo.picture.description'),
      tag: t('demo.picture.tag'),
    },
  };
}
