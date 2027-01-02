import type { LiveTemplate } from '@/lib/code-studio/liveTemplates'

const languages = ['blood'] as const

/** Forms of the Blood grammar (`editors/tree-sitter/grammar.js` and the language reference of its guide). */
export const bloodLiveTemplates: readonly LiveTemplate[] = [
  { id: 'blood.fn', abbreviation: 'fn', description: 'Function', languages, body: 'fn $NAME$() {\n\t$END$\n}' },
  { id: 'blood.pfn', abbreviation: 'pfn', description: 'Public function', languages, body: 'pub fn $NAME$() {\n\t$END$\n}' },
  { id: 'blood.test', abbreviation: 'test', description: 'Test', languages, body: 'test "$NAME$" {\n\tassert $CONDITION$$END$\n}' },
  { id: 'blood.struct', abbreviation: 'struct', description: 'Struct', languages, body: 'struct $NAME$ {\n\t$FIELD$: $FIELD_TYPE$,\n\t$END$\n}' },
  { id: 'blood.enum', abbreviation: 'enum', description: 'Enum', languages, body: 'enum $NAME$ {\n\t$FIRST$,\n\t$SECOND$,\n\t$END$\n}' },
  { id: 'blood.match', abbreviation: 'match', description: 'Match on a value', languages, body: 'match $VALUE$ {\n\t$PATTERN$ => $RESULT$,\n\t_ => $DEFAULT_RESULT$,$END$\n}' },
  { id: 'blood.for', abbreviation: 'for', description: 'Loop over a collection', languages, body: 'for $ITEM$ in $ITEMS$ {\n\t$END$\n}' },
  { id: 'blood.impl', abbreviation: 'impl', description: 'Implementation of a trait', languages, body: 'impl $TRAIT_NAME$ for $TYPE_NAME$ {\n\tfn $METHOD$(value: Self) {\n\t\t$END$\n\t}\n}' },
  { id: 'blood.trait', abbreviation: 'trait', description: 'Trait', languages, body: 'trait $NAME$ {\n\tfn $METHOD$(value: Self);$END$\n}' },
  { id: 'blood.main', abbreviation: 'main', description: 'Entry point that can print', languages, body: 'pub fn main() needs { std.sys.Stdio } fails { std.sys.IoError } {\n\t$END$\n}' },
]
