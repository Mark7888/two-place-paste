/** The languages this build has, each in its own name, one of them picked. */

import React from 'react';
import { Pressable, Text, View } from 'react-native';

import { Icon } from './icons';
import { languages } from './i18n';
import { colors, styles } from './theme';

export function LanguageChoice({
  value,
  onChange,
}: {
  value: string;
  onChange: (tag: string) => void;
}): React.JSX.Element {
  return (
    <View accessibilityRole="radiogroup" style={{ gap: 8 }}>
      {languages.map(({ tag, name }) => {
        const picked = tag === value;
        return (
          <Pressable
            key={tag}
            accessibilityRole="radio"
            accessibilityState={{ checked: picked }}
            accessibilityLanguage={tag}
            onPress={() => onChange(tag)}
            android_ripple={{ color: colors.accentSoft }}
            style={[styles.choice, picked && { borderColor: colors.accent }]}
          >
            <Text style={[styles.choiceTitle, { flex: 1 }]}>{name}</Text>
            {picked && <Icon name="check" size={20} color={colors.accent} />}
          </Pressable>
        );
      })}
    </View>
  );
}
