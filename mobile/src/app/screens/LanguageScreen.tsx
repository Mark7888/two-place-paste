/**
 * The first screen of a new install: which language the app should be in. The
 * system's is already picked. Picking another shows it at once; Continue is
 * what chooses it.
 */

import React from 'react';
import { useTranslation } from 'react-i18next';
import { Text } from 'react-native';

import { chooseLanguage, previewLanguage, useLanguage } from '../i18n';
import { LanguageChoice } from '../LanguageChoice';
import { styles } from '../theme';
import { Button, Screen } from '../ui';

export function LanguageScreen(): React.JSX.Element {
  const { t } = useTranslation();
  const language = useLanguage();

  return (
    <Screen>
      <Text style={styles.title}>{t('language.title')}</Text>
      <Text style={styles.muted}>{t('language.why')}</Text>
      <LanguageChoice value={language.tag} onChange={previewLanguage} />
      <Button
        label={t('language.continue')}
        onPress={() => {
          // The screen closes either way, in the language picked. If Android
          // did not keep it, it is asked again at the next launch.
          void chooseLanguage(language.tag).catch(() => undefined);
        }}
      />
    </Screen>
  );
}
