import { normalizeSupportedLocale, type SupportedLocale } from '../i18n/resolveDefaultLocale.ts'

export const ORION_ENTRY_LANG_QUERY_KEY = 'lang'

/** Resolve a valid Orion entry `lang` hint; blank or unsupported values return null. */
export function resolveOrionEntryLang(raw?: string | null): SupportedLocale | null {
  return normalizeSupportedLocale(raw)
}

/** Read and validate Orion's `lang` entry hint from a location search string. */
export function readOrionEntryLang(search?: string | null): SupportedLocale | null {
  if (!search) return null
  try {
    const params = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search)
    return resolveOrionEntryLang(params.get(ORION_ENTRY_LANG_QUERY_KEY))
  } catch {
    return null
  }
}

/**
 * Remove the `lang` entry hint from a same-origin href while preserving the
 * path, remaining query parameters and hash.
 */
export function stripOrionEntryLangFromLocation(href: string): { changed: boolean; href: string } {
  try {
    const url = new URL(href, 'http://localhost')
    if (!url.searchParams.has(ORION_ENTRY_LANG_QUERY_KEY)) return { changed: false, href }
    url.searchParams.delete(ORION_ENTRY_LANG_QUERY_KEY)
    return { changed: true, href: `${url.pathname}${url.search}${url.hash}` }
  } catch {
    return { changed: false, href }
  }
}
