import type { editor } from 'monaco-editor'

export function codeStudioSyntaxRules(light: boolean): editor.ITokenThemeRule[] {
  return [
    { token: 'comment', foreground: light ? '596574' : '888B96', fontStyle: '' },
    { token: 'keyword', foreground: light ? '7C3AAD' : 'A7B1E4' },
    { token: 'keyword.control', foreground: light ? '7C3AAD' : 'A7B1E4' },
    { token: 'string', foreground: light ? '386D21' : '9FBE98' },
    { token: 'string.escape', foreground: light ? '9A5016' : 'DAB573' },
    { token: 'number', foreground: light ? '9A5016' : 'DAB573' },
    ...(light ? [] : [
      { token: 'namespace', foreground: 'DAB573' },
      { token: 'type', foreground: '93B7BF' },
      { token: 'function', foreground: 'A6C1D8' },
      { token: 'method', foreground: 'A6C1D8' },
      { token: 'delimiter', foreground: '919198' },
    ]),
    // Monarch appends the language id, so this reaches .blood files only.
    { token: 'entity.name.function.blood', foreground: light ? 'B42332' : 'F47171' },
    { token: 'invalid', foreground: light ? 'B42332' : 'FF8994', fontStyle: 'underline' },
  ]
}

export function codeStudioGutterColors(light: boolean): editor.IColors {
  return {
    'editorLineNumber.foreground': light ? '#647184' : '#888891',
    'editorLineNumber.activeForeground': light ? '#172331' : '#C7C7CD',
    'editorGutter.foldingControlForeground': light ? '#647184' : '#A4AFBC',
    'editorIndentGuide.activeBackground1': light ? '#8997A8' : '#637183',
    'editorError.foreground': light ? '#B42332' : '#FF8994',
    'editorWarning.foreground': light ? '#956000' : '#DAB573',
    'editorInfo.foreground': light ? '#0369A1' : '#7DD3FC',
    'editorOverviewRuler.errorForeground': light ? '#B42332' : '#FF8994',
    'editorOverviewRuler.warningForeground': light ? '#956000' : '#DAB573',
    'editor.lineHighlightBorder': '#00000000',
  }
}
