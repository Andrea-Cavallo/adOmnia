import type { Monaco } from '@/lib/monacoRef'

const KEY = String.raw`(?:[^=:\s\\]|\\.)+`
const SEPARATOR = String.raw`(\s*[=:]\s*|\s+)`
// A value piece: anything but the start of a ${placeholder} or a backslash, or an escaped character.
const TEXT = String.raw`(?:[^$\\]|\$(?!\{)|\\.)`

/**
 * Java `.properties` (application.properties, Quarkus/Spring profiles): the whole key is one token, dots
 * and dashes included — Monaco's `ini` grammar coloured only the last word before `=`. A `%test,prod.`
 * profile prefix, `=`/`:`/space separators, `${placeholders}`, numbers, booleans and `\` continuations.
 *
 * Monarch never matches at the end of a line, so the rule that reaches it is the one that leaves `value`;
 * every group of a rule must match (possibly empty), and with groups the next state is in the last action.
 */
export const PROPERTIES_LANGUAGE: Monaco.languages.IMonarchLanguage = {
  tokenizer: {
    root: [
      [/^\s*[#!].*$/, 'comment'],
      // A key with no value stays on its line.
      [new RegExp(String.raw`^(\s*)(%[\w,-]+\.)(${KEY})(\s*[=:]?\s*)$`), ['', 'type', 'key', 'delimiter']],
      [new RegExp(String.raw`^(\s*)(${KEY})(\s*[=:]?\s*)$`), ['', 'key', 'delimiter']],
      [new RegExp(String.raw`^(\s*)(%[\w,-]+\.)(${KEY})${SEPARATOR}`), ['', 'type', 'key', { token: 'delimiter', next: '@value' }]],
      [new RegExp(String.raw`^(\s*)(${KEY})${SEPARATOR}`), ['', 'key', { token: 'delimiter', next: '@value' }]],
      [/.+/, ''],
    ],
    value: [
      [/\$\{[^}]*\}\s*$/, 'variable', '@pop'],
      [/\$\{[^}]*\}/, 'variable'],
      // A trailing backslash continues the value on the next line: stay in this state.
      [/\\$/, 'string.escape'],
      [/\s*(?:true|false)\s*$/, 'keyword', '@pop'],
      [/\s*-?\d+(?:\.\d+)?(?:ms|s|m|h|d|[kKmMgG][bB]?)?\s*$/, 'number', '@pop'],
      [new RegExp(`${TEXT}+$`), 'string', '@pop'],
      [new RegExp(String.raw`${TEXT}+?(?=\$\{|\\$)`), 'string'],
      [/./, 'string'],
    ],
  },
}
