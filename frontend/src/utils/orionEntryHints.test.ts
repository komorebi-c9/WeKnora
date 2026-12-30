import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  readOrionEntryLang,
  resolveOrionEntryLang,
  stripOrionEntryLangFromLocation,
} from './orionEntryHints.ts'

test('resolveOrionEntryLang maps supported values and rejects unknown languages', () => {
  assert.equal(resolveOrionEntryLang('en-US'), 'en-US')
  assert.equal(resolveOrionEntryLang('ja-JP'), 'ja-JP')
  assert.equal(resolveOrionEntryLang('zh-TW'), 'zh-TW')
  assert.equal(resolveOrionEntryLang('zh-Hant-HK'), 'zh-TW')
  assert.equal(resolveOrionEntryLang('en'), 'en-US')
  assert.equal(resolveOrionEntryLang('fr-FR'), null)
  assert.equal(resolveOrionEntryLang('es-ES'), null)
  assert.equal(resolveOrionEntryLang(''), null)
  assert.equal(resolveOrionEntryLang(null), null)
})

test('readOrionEntryLang reads lang from a location search string', () => {
  assert.equal(readOrionEntryLang('?lang=ja-JP&x=1'), 'ja-JP')
  assert.equal(readOrionEntryLang('lang=en-US'), 'en-US')
  assert.equal(readOrionEntryLang('?lang=fr-FR'), null)
  assert.equal(readOrionEntryLang('?x=1'), null)
  assert.equal(readOrionEntryLang(''), null)
})

test('stripOrionEntryLangFromLocation removes only lang and preserves the rest', () => {
  const stripped = stripOrionEntryLangFromLocation(
    '/lolr-knowledge/?NS-TOKEN=jwt&lang=ja-JP&view=week#/platform/knowledge-bases',
  )
  assert.equal(stripped.changed, true)
  assert.equal(
    stripped.href,
    '/lolr-knowledge/?NS-TOKEN=jwt&view=week#/platform/knowledge-bases',
  )

  const untouched = stripOrionEntryLangFromLocation('/lolr-knowledge/?x=1#/list')
  assert.deepEqual(untouched, { changed: false, href: '/lolr-knowledge/?x=1#/list' })
})
