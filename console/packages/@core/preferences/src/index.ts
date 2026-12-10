import type { Preferences } from './types';

import { preferencesManager } from './preferences';

export const {
  getPreferences,
  getCustomPreferences,
  getInitialCustomPreferences,
  getPreferencesExtension,
  updatePreferences,
  updateCustomPreferences,
  resetPreferences,
  clearCache,
  initPreferences,
} = preferencesManager;

export const preferences: Preferences = getPreferences();

export { preferencesManager };

export * from './constants';
export { DEFAULT_AVATAR, DEFAULT_LOGO } from './default-images';
export type * from './types';
export * from './use-preferences';
