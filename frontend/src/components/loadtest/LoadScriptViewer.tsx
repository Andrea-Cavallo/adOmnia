import { Editor } from '@monaco-editor/react'
import { applyAdomniaMonacoTheme, configureMonacoLoader, useAdomniaEditorTheme } from '@/lib/monacoSetup'

configureMonacoLoader()

export default function LoadScriptViewer({ code }: { code: string }) {
  const theme = useAdomniaEditorTheme()
  return (
    <Editor language="javascript" theme={theme} beforeMount={applyAdomniaMonacoTheme} value={code}
      options={{ readOnly: true, domReadOnly: true, automaticLayout: true, minimap: { enabled: false },
        fontSize: 13, lineHeight: 21, wordWrap: 'on', lineNumbersMinChars: 3, scrollBeyondLastLine: false,
        padding: { top: 12, bottom: 12 }, scrollbar: { alwaysConsumeMouseWheel: false } }} />
  )
}
