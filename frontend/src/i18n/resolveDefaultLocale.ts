export const SUPPORTED_LOCALES = ['zh-CN', 'zh-TW', 'en-US', 'ru-RU', 'ko-KR', 'ja-JP'] as const
export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number]

export const BUILT_IN_DEFAULT: SupportedLocale = 'zh-CN'

function isSupportedLocale(value: string): value is SupportedLocale {
  return (SUPPORTED_LOCALES as readonly string[]).includes(value)
}

/** Resolve a supported locale from user/URL input; unsupported values return null. */
export function normalizeSupportedLocale(raw?: string | null): SupportedLocale | null {
  const trimmed = raw?.trim() ?? ''
  if (!trimmed) return null
  if ((SUPPORTED_LOCALES as readonly string[]).includes(trimmed)) {
    return trimmed as SupportedLocale
  }
  const lower = trimmed.toLowerCase()
  if (
    lower === 'zh-tw' ||
    lower === 'zh-hk' ||
    lower === 'zh-mo' ||
    lower.startsWith('zh-hant')
  ) {
    return 'zh-TW'
  }
  if (lower.startsWith('zh')) return 'zh-CN'
  if (lower.startsWith('en')) return 'en-US'
  if (lower.startsWith('ru')) return 'ru-RU'
  if (lower.startsWith('ko')) return 'ko-KR'
  if (lower.startsWith('ja')) return 'ja-JP'
  return null
}

/** Resolve deployment default locale before any user preference is applied. */
export function resolveDefaultLocale(
  runtimeLocale?: string | null,
  buildTimeLocale?: string | null,
): SupportedLocale {
  const raw = runtimeLocale || buildTimeLocale || BUILT_IN_DEFAULT
  const candidate = typeof raw === 'string' ? raw.trim() : BUILT_IN_DEFAULT
  return isSupportedLocale(candidate) ? candidate : BUILT_IN_DEFAULT
}

export interface InitialLocaleSources {
  urlLang?: string | null
  storedLocale?: string | null
  runtimeLocale?: string | null
  buildTimeLocale?: string | null
}

/** Prefer a valid entry `lang`, then the stored preference, then deployment defaults. */
export function resolveInitialLocalePreference(
  sources: InitialLocaleSources,
): SupportedLocale {
  const fromUrl = normalizeSupportedLocale(sources.urlLang)
  if (fromUrl) return fromUrl

  const fromStore = normalizeSupportedLocale(sources.storedLocale)
  if (fromStore) return fromStore

  return resolveDefaultLocale(sources.runtimeLocale, sources.buildTimeLocale)
}
