import { Editor } from '@monaco-editor/react'
import { applyAdomniaMonacoTheme, configureMonacoLoader, useAdomniaEditorTheme } from '@/lib/monacoSetup'

configureMonacoLoader()

/** Read only unless onChange is given (the Performance Lab edits its own copy of the request). */
export default function LoadScriptViewer({ code, onChange }: { code: string; onChange?: (code: string) => void }) {
  const theme = useAdomniaEditorTheme()
  const readOnly = !onChange
  return (
    <Editor language="javascript" theme={theme} beforeMount={applyAdomniaMonacoTheme} value={code}
      onChange={onChange ? (value) => onChange(value ?? '') : undefined}
      options={{ readOnly, domReadOnly: readOnly, automaticLayout: true, minimap: { enabled: false },
        fontSize: 13, lineHeight: 21, wordWrap: 'on', lineNumbersMinChars: 3, scrollBeyondLastLine: false,
        padding: { top: 12, bottom: 12 }, scrollbar: { alwaysConsumeMouseWheel: false } }} />
  )
}
