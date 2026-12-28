import type { languages } from 'monaco-editor'

const INTEGER_SUFFIX = '(?:[ui](?:8|16|32|64))?'

/** Blood grammar: its language server sends no semantic tokens, so every colour comes from here. */
export const BLOOD_LANGUAGE: languages.IMonarchLanguage = {
  declarations: ['fn', 'struct', 'enum', 'trait', 'impl', 'service', 'layer', 'bundle', 'type', 'test', 'prop', 'namespace', 'pub', 'priv', 'mut', 'move', 'view', 'linear', 'shareable', 'extern', 'default', 'dyn'],
  control: ['if', 'else', 'match', 'loop', 'while', 'for', 'in', 'continue', 'return', 'break', 'try', 'catch', 'defer', 'errdefer', 'provide', 'let', 'const', 'requires', 'ensures', 'needs', 'fails', 'where', 'from', 'is', 'assert', 'fail', 'quote', 'true', 'false', 'self', 'Self'],
  scalars: ['bool', 'str', 'u8', 'u16', 'u32', 'u64', 'i8', 'i16', 'i32', 'i64', 'f16', 'f32', 'f64'],
  tokenizer: {
    root: [
      [/\/\/\/.*$/, 'comment.doc'],
      [/\/\/.*$/, 'comment'],
      [/@#?[A-Za-z_][\w.]*/, 'annotation'],
      [/\br(#*)"/, { token: 'string', next: '@raw.$1' }],
      [/\br#[A-Za-z_]\w*/, 'identifier'],
      [/"""\s*$/, 'string', '@block'],
      [/\b[bc]"/, 'string', '@bytes'],
      [/"/, 'string', '@string'],
      [/'(?:\\(?:x[\da-fA-F]{2}|u\{\+?[\da-fA-F]+\}|.)|[^\\'])'/, 'string'],
      // Task blocks are keywords only right before their body: `all` and `race` are valid names elsewhere.
      [/\b(?:fork|all|race_ok|race|scope)(?=\s*\{)|\bscope(?=\s*\(\s*max_concurrency)|\bwith_timeout(?=\s*\()/, 'keyword'],
      [new RegExp(`\\b0(?:[xX][\\da-fA-F_]+?|[oO][0-7_]+?|[bB][01_]+?)${INTEGER_SUFFIX}\\b`), 'number'],
      [/\b\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d[\d_]*)?(?:[ui](?:8|16|32|64)|f32|f64)?\b/, 'number'],
      [/\b[A-Z]\w*/, { cases: { '@control': 'keyword', '@default': 'type.identifier' } }],
      [/\b[a-z_]\w*(?=\s*\()/, { cases: { '@declarations': 'keyword', '@control': 'keyword', '@default': 'entity.name.function' } }],
      [/\b[a-z_]\w*/, { cases: { '@declarations': 'keyword', '@control': 'keyword', '@scalars': 'type', '@default': 'identifier' } }],
      [/[{}()[\]]/, '@brackets'],
      [/[-+*/%&|^!~=<>?]+|\.\.[.=]?/, 'operator'],
      [/[.,:;]/, 'delimiter'],
    ],
    text: [
      [/\\(?:x[\da-fA-F]{2}|u\{\+?[\da-fA-F]+\}|.)/, 'string.escape'],
      [/\$\$/, 'string.escape'],
      [/\$\{/, 'delimiter.bracket', '@interpolation'],
      [/\$[A-Za-z_]\w*/, 'variable'],
      [/[^\\$"]+/, 'string'],
    ],
    // Strings stop at the end of the line, so an unclosed quote does not recolour the file.
    string: [[/"/, 'string', '@pop'], [/[^\\$"]+$/, 'string', '@pop'], { include: '@text' }, [/\$/, 'string']],
    block: [[/^\s*"""/, 'string', '@pop'], { include: '@text' }, [/[$"]/, 'string']],
    bytes: [[/"/, 'string', '@pop'], [/[^\\"]+$/, 'string', '@pop'], [/\\./, 'string.escape'], [/[^\\"]+/, 'string']],
    raw: [
      [/"(#*)/, { cases: { '$1==$S2': { token: 'string', next: '@pop' }, '@default': 'string' } }],
      [/[^"]+/, 'string'],
    ],
    interpolation: [[/\}/, 'delimiter.bracket', '@pop'], [/\{/, 'delimiter.bracket', '@braces'], { include: '@root' }],
    braces: [[/\}/, 'delimiter.bracket', '@pop'], [/\{/, 'delimiter.bracket', '@push'], { include: '@root' }],
  },
}

export const BLOOD_CONFIGURATION: languages.LanguageConfiguration = {
  comments: { lineComment: '//' },
  brackets: [['{', '}'], ['[', ']'], ['(', ')']],
  autoClosingPairs: [{ open: '{', close: '}' }, { open: '[', close: ']' }, { open: '(', close: ')' }, { open: '"', close: '"', notIn: ['string'] }],
  surroundingPairs: [{ open: '{', close: '}' }, { open: '[', close: ']' }, { open: '(', close: ')' }, { open: '"', close: '"' }],
  indentationRules: { increaseIndentPattern: /\{\s*$/, decreaseIndentPattern: /^\s*\}/ },
}
