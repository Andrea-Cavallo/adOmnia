import { describe, expect, it } from 'vitest'
import { CODE_STUDIO_COMMANDS, commandAvailability, commandChecked, commandForKey, formatBinding, type CodeStudioCommandContext } from './codeStudioCommands'

const key = (partial: Partial<Parameters<typeof commandForKey>[0]>) => ({
  key: '', ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...partial,
})

describe('Code Studio commands', () => {
  it('distinguishes save from save all and build from sidebar toggle', () => {
    expect(commandForKey(key({ key: 's', ctrlKey: true }))?.id).toBe('file.save')
    expect(commandForKey(key({ key: 'S', ctrlKey: true, shiftKey: true }))?.id).toBe('file.saveAll')
    expect(commandForKey(key({ key: 'B', metaKey: true, shiftKey: true }))?.id).toBe('run.build')
    expect(commandForKey(key({ key: 'b', ctrlKey: true }))).toBeNull()
  })

  it('claims Ctrl+W for the editor instead of the hidden HTTP tabs', () => {
    expect(commandForKey(key({ key: 'w', ctrlKey: true }))?.id).toBe('file.closeEditor')
  })

  it('leaves Monaco-owned bindings to the editor', () => {
    expect(commandForKey(key({ key: 'f', ctrlKey: true }))).toBeNull()
    expect(commandForKey(key({ key: 'z', ctrlKey: true }))).toBeNull()
  })

  it('matches Alt+digit by physical key and F5 variants exactly', () => {
    expect(commandForKey(key({ key: '¡', code: 'Digit7', altKey: true }))?.id).toBe('view.toggleStructure')
    expect(commandForKey(key({ key: 'F5', ctrlKey: true }))?.id).toBe('run.run')
    expect(commandForKey(key({ key: 'F5', shiftKey: true }))?.id).toBe('run.stop')
    expect(commandForKey(key({ key: 'F5', ctrlKey: true, shiftKey: true }))?.id).toBe('run.restart')
  })

  it('opens the AI hub on Alt+2 and leaves the Context Inspector on Alt+9', () => {
    expect(commandForKey(key({ key: '2', code: 'Digit2', altKey: true }))?.id).toBe('tools.aiHub')
    expect(commandForKey(key({ key: '9', code: 'Digit9', altKey: true }))?.id).toBe('view.contextInspector')
  })

  it('has no duplicate intercepted bindings', () => {
    const seen = new Set<string>()
    for (const command of CODE_STUDIO_COMMANDS) {
      if (command.editorOwned) continue
      for (const binding of [command.binding, ...(command.altBindings ?? [])]) {
        if (!binding) continue
        const label = formatBinding(binding, false)
        expect(seen.has(label), label).toBe(false)
        seen.add(label)
      }
    }
  })

  it('steps over with F8, F6 and F10 and resumes with F9 or F5', () => {
    for (const stepKey of ['F8', 'F6', 'F10']) expect(commandForKey(key({ key: stepKey }))?.id).toBe('debug.stepOver')
    expect(commandForKey(key({ key: 'F9' }))?.id).toBe('debug.resume')
    expect(commandForKey(key({ key: 'F5' }))?.id).toBe('debug.resume')
    expect(commandForKey(key({ key: 'F7' }))?.id).toBe('debug.stepInto')
  })

  it('formats bindings per platform', () => {
    expect(formatBinding({ key: 'b', mod: true, shift: true }, false)).toBe('Ctrl+Shift+B')
    expect(formatBinding({ key: 'b', mod: true, shift: true }, true)).toBe('⌘⇧B')
  })
})

describe('Code Studio command availability', () => {
  const ready: CodeStudioCommandContext = {
    hasSession: true, maximized: false, projectOpen: true, documentCount: 2, hasClosedDocuments: false, split: false, authorized: true, toolchainReady: true, running: false, restartable: true,
    hasEditor: true, activeDocumentDirty: true, sessionDirty: true, structureOpen: true, bottomOpen: false, showIgnored: false,
    lspState: 'ready', goplsAvailable: true, formatOnSave: true, importsOnSave: false, gofumpt: false, staticcheck: false,
    lintOnSave: false, linterAvailable: true, linting: false,
    semanticHighlighting: true, inlayHints: false, semanticTokensSupported: true, inlayHintsSupported: false,
    debugState: 'none', vcsAvailable: false, vcsChanges: 0, vcsConflicts: 0, canGoBack: false, canGoForward: false, bookmarkCount: 0,
  }

  it('disables server-side commands in Remote SSH sessions with a reason, and keeps local sessions unchanged', () => {
    const remote = { ...ready, remoteSession: true }
    expect(commandAvailability('run.run', remote)).toBe(true)
    expect(commandAvailability('run.testAll', remote)).toBe(true)
    expect(commandAvailability('run.run', { ...remote, toolchainReady: false })).toMatch(/on the server/)
    expect(commandAvailability('run.startWorkspace', remote)).toMatch(/Remote SSH/)
    for (const id of ['debug.debug', 'debug.toggleBreakpoint', 'go.installDelve'] as const) expect(commandAvailability(id, remote), id).toBe(true)
    for (const id of ['debug.attach', 'debug.remote'] as const) expect(commandAvailability(id, remote), id).toMatch(/Remote SSH/)
    expect(commandAvailability('run.testChanged', remote)).toBe(true)
    for (const id of ['vcs.pull', 'vcs.push', 'vcs.fetch'] as const) {
      expect(commandAvailability(id, { ...remote, vcsAvailable: true })).toBe(true)
      expect(commandAvailability(id, { ...remote, vcsAvailable: false })).toMatch(/repository/)
      expect(commandAvailability(id, { ...remote, authorized: false })).toMatch(/Trust/)
    }
    expect(commandAvailability('vcs.commit', { ...remote, vcsAvailable: true, vcsChanges: 1 })).toBe(true)
    expect(commandAvailability('vcs.commit', { ...remote, authorized: false })).toMatch(/Trust this remote folder/)
    expect(commandAvailability('file.save', remote)).toBe(true)
    expect(commandAvailability('file.localHistory', remote)).toMatch(/keeps no copy/)
    expect(commandAvailability('file.localHistory', ready)).toBe(true)
    expect(commandAvailability('nav.findInFiles', remote)).toBe(true)
    for (const id of ['nav.declaration', 'nav.usages', 'code.completion', 'code.reformat', 'code.organizeImports', 'code.quickFix', 'go.lspRestart', 'go.lspInstall', 'code.rename', 'code.changeSignature', 'code.moveSymbol', 'code.moveToNewFile', 'code.implementInterface', 'code.generate'] as const) expect(commandAvailability(id, remote), id).toBe(true)
    expect(commandAvailability('nav.declaration', { ...remote, lspState: 'stopped' })).toMatch(/language server/)
    // A Blood or Rust file has its own server: gopls says nothing about it.
    expect(commandAvailability('nav.usages', { ...ready, lspState: 'stopped', editorServerState: 'ready' })).toBe(true)
    expect(commandAvailability('nav.usages', { ...ready, editorServerState: 'starting' })).toMatch(/Waiting/)
    expect(commandAvailability('nav.usages', { ...ready, editorServerState: 'missing' })).toMatch(/not installed/)
    expect(commandAvailability('nav.usages', { ...ready, editorServerState: 'crashed' })).toMatch(/stopped with an error/)
    // A README in a Go project whose own server is not installed: what needs no server of that file still works.
    for (const id of ['nav.recentLocations', 'nav.lastEdit', 'nav.nextProblem', 'nav.previousProblem', 'code.changeImpact', 'code.reformat'] as const) {
      expect(commandAvailability(id, { ...ready, editorServerState: 'missing' }), id).toBe(true)
      expect(commandAvailability(id, { ...ready, hasEditor: false }), id).toMatch(/Open a file/)
    }
    // Every ready server is asked for the symbols, not only gopls.
    expect(commandAvailability('nav.symbol', { ...ready, lspState: 'stopped', editorServerState: 'ready' })).toBe(true)
    expect(commandAvailability('nav.symbol', { ...ready, lspState: 'stopped' })).toMatch(/Waiting/)
    for (const id of ['code.changeImpact', 'code.lint', 'go.installGolangci'] as const) expect(commandAvailability(id, remote), id).toMatch(/Remote SSH/)
    expect(commandAvailability('code.fakeRun', remote)).toMatch(/not sent to an AI/)
    expect(commandAvailability('code.fakeRun', ready)).toBe(true)
    // Not trusted: the panel opens and offers to trust the project. Trusted: the server is on its way.
    expect(commandAvailability('code.fakeRun', { ...ready, authorized: false, lspState: 'stopped' })).toBe(true)
    expect(commandAvailability('code.fakeRun', { ...ready, lspState: 'starting' })).toMatch(/Waiting/)
    expect(commandAvailability('go.trust', { ...remote, authorized: false })).toBe(true)
    for (const id of ['java.debugMain', 'java.runTest', 'java.mvnTest', 'java.selectJdk', 'python.selectInterpreter', 'python.installDebugpy', 'rust.installDebugger', 'rust.selectToolchain', 'web.installTools', 'web.installDebugger'] as const) {
      expect(commandAvailability(id, remote), id).toBe(true)
      expect(commandAvailability(id, ready), id).toBe(true)
      if (!id.endsWith('Jdk') && !id.includes('select')) expect(commandAvailability(id, { ...remote, authorized: false }), id).toMatch(/[Tt]rust/)
    }
    for (const id of ['java.jvmMonitor', 'java.osgi', 'java.camelDebug', 'python.attach', 'rust.attach', 'cpp.installDebugger'] as const) expect(commandAvailability(id, remote), id).toMatch(/this computer/)
    expect(commandAvailability('preview.goLive', remote)).toMatch(/Ports panel/)
    expect(commandAvailability('run.run', { ...remote, webOnly: true })).toBe(true)
    // What Run can start, Restart can start again: a Python project does not need Go.
    expect(commandAvailability('run.restart', { ...remote, restartable: true, hasGo: false, toolchainReady: false })).toBe(true)
    // No Go module, no Go SDK: the other languages run and debug with their own tools, here and on a server.
    for (const context of [ready, remote]) {
      for (const id of ['run.run', 'run.build', 'run.context', 'run.rerunFailedTests', 'debug.debug'] as const) expect(commandAvailability(id, { ...context, hasGo: false, toolchainReady: false }), id).toBe(true)
      expect(commandAvailability('run.run', { ...context, hasGo: false, toolchainReady: false, authorized: false })).toMatch(/[Tt]rust/)
    }
    expect(commandAvailability('remote.disconnect', remote)).toBe(true)
    expect(commandAvailability('nav.searchEverywhere', { ...remote, lspState: 'stopped' })).toBe(true)
    expect(commandAvailability('remote.disconnect', { ...ready, hasSession: false })).toMatch(/remote folder/)
    expect(commandAvailability('remote.disconnect', ready)).toMatch(/remote folder/)
    expect(commandAvailability('remote.ports', remote)).toBe(true)
    expect(commandAvailability('remote.ports', ready)).toMatch(/remote folder/)
    expect(commandAvailability('remote.connect', { ...ready, hasSession: false })).toBe(true)
    expect(commandAvailability('run.run', ready)).toBe(commandAvailability('run.run', { ...ready, remoteSession: false }))
  })

  it('allows local templates and workspace history without a language server', () => {
    const offline = { ...ready, lspState: 'stopped' as const, goplsAvailable: false, authorized: false, workspaceUndo: true, workspaceRedo: true }
    for (const id of ['code.insertLiveTemplate', 'code.surroundWith', 'code.importLiveTemplates', 'code.exportLiveTemplates', 'edit.undoWorkspace', 'edit.redoWorkspace'] as const) {
      expect(commandAvailability(id, offline), id).toBe(true)
    }
    expect(commandAvailability('code.insertLiveTemplate', { ...offline, hasEditor: false })).toMatch(/Open/)
    expect(commandAvailability('edit.undoWorkspace', { ...offline, workspaceUndo: false })).toMatch(/No workspace/)
  })

  it('disables editor features the running gopls does not provide', () => {
    expect(commandAvailability('code.semanticHighlighting', ready)).toBe(true)
    expect(commandAvailability('code.inlayHints', ready)).toMatch(/does not provide/)
    expect(commandChecked('code.semanticHighlighting', ready)).toBe(true)
    expect(commandChecked('code.inlayHints', ready)).toBe(false)
  })

  it('shows the explanation card switch after Sticky Scopes', () => {
    const appearance = CODE_STUDIO_COMMANDS.filter((command) => command.menu === 'view' && command.group === 'Appearance').map(({ label }) => label)
    expect(appearance.slice(0, 2)).toEqual(['Sticky Scopes', 'Explanation Card'])
    const prefs = { stickyScroll: false, fontLigatures: false, typeHints: false, autoSave: false, trimTrailingWhitespace: false }
    expect(commandChecked('view.explainCard', { ...ready, editorPrefs: { ...prefs, explainCard: true } })).toBe(true)
    expect(commandChecked('view.explainCard', { ...ready, editorPrefs: { ...prefs, explainCard: false } })).toBe(false)
  })

  it('offers the quick looks and More Themes in View, also without a project or in a detached window', () => {
    const themes = CODE_STUDIO_COMMANDS.filter((command) => command.group === 'Theme')
    expect(themes.map(({ id, menu, label }) => [id, menu, label])).toEqual([
      ['view.themeDark', 'view', 'Dark'], ['view.themeAnthracite', 'view', 'Anthracite'], ['view.themeWhite', 'view', 'White'], ['view.themeMore', 'view', 'More Themes…'],
    ])
    for (const { id } of themes) expect(commandAvailability(id, { ...ready, hasSession: false, hasEditor: false, detached: true })).toBe(true)
    const checked = (look: CodeStudioCommandContext['look']) => themes.filter(({ id }) => commandChecked(id, { ...ready, look })).map(({ id }) => id)
    expect(checked('dark')).toEqual(['view.themeDark'])
    expect(checked('anthracite')).toEqual(['view.themeAnthracite'])
    expect(checked('light')).toEqual(['view.themeWhite'])
  })

  it('offers the blood effect as a checkable item of the Blood menu and explains when low resources hides it', () => {
    expect(CODE_STUDIO_COMMANDS.find((command) => command.id === 'blood.effect')).toMatchObject({ menu: 'blood', label: 'Blood Effect While Running', group: 'Appearance', requires: { language: 'blood' } })
    const prefs = { stickyScroll: false, explainCard: false, fontLigatures: false, typeHints: false, autoSave: false, trimTrailingWhitespace: false }
    expect(commandChecked('blood.effect', { ...ready, editorPrefs: { ...prefs, bloodEffect: true } })).toBe(true)
    expect(commandChecked('blood.effect', { ...ready, editorPrefs: { ...prefs, bloodEffect: false } })).toBe(false)
    expect(commandAvailability('blood.effect', { ...ready, hasSession: false, languages: undefined })).toBe(true)
    expect(commandAvailability('blood.effect', { ...ready, languages: undefined, lowResources: true })).toBe('Low-Resource Mode hides the effect (View → Low-Resource Mode)')
  })

  it('enables stepping only while paused and gives F8 back to the editor otherwise', () => {
    expect(commandAvailability('debug.stepOver', ready)).toMatch(/not paused/)
    expect(commandAvailability('debug.stepOver', { ...ready, debugState: 'stopped' })).toBe(true)
    expect(commandAvailability('debug.pause', { ...ready, debugState: 'running' })).toBe(true)
    expect(commandAvailability('debug.stop', ready)).toMatch(/No debug/)
    expect(commandAvailability('debug.debug', { ...ready, authorized: false })).toMatch(/Trust/)
    expect(commandAvailability('rust.attach', { ...ready, authorized: false })).toMatch(/Trust/)
    expect(commandAvailability('rust.attach', ready)).toBe(true)
    const stepOver = commandForKey({ key: 'F8', ctrlKey: false, metaKey: false, shiftKey: false, altKey: false })
    expect(stepOver?.id).toBe('debug.stepOver')
    expect(stepOver?.passThroughWhenUnavailable).toBe(true)
    expect(commandForKey({ key: 'F8', ctrlKey: true, metaKey: false, shiftKey: false, altKey: false })?.id).toBe('debug.toggleBreakpoint')
    expect(commandForKey({ key: 'F9', ctrlKey: false, metaKey: false, shiftKey: true, altKey: false })?.id).toBe('debug.debug')
    expect(commandForKey({ key: 'F9', ctrlKey: false, metaKey: false, shiftKey: false, altKey: true })?.id).toBe('debug.runToCursor')
    expect(commandForKey({ key: 'F8', ctrlKey: true, metaKey: false, shiftKey: true, altKey: false })?.id).toBe('debug.viewBreakpoints')
    expect(commandAvailability('debug.runToCursor', { ...ready, debugState: 'running' })).toMatch(/not paused/)
  })

  it('explains why run commands are blocked without trust or SDK', () => {
    expect(commandAvailability('run.run', { ...ready, authorized: false })).toMatch(/Trust/)
    expect(commandAvailability('run.build', { ...ready, hasGo: true, buildNeedsGo: false, toolchainReady: false })).toBe(true)
    expect(commandAvailability('run.build', { ...ready, buildNeedsGo: false, authorized: false })).toMatch(/Trust/)
    expect(commandAvailability('run.build', { ...ready, toolchainReady: false })).toMatch(/Go SDK/)
    expect(commandAvailability('run.startWorkspace', { ...ready, toolchainReady: false })).toBe(true)
    expect(commandAvailability('run.run', ready)).toBe(true)
  })

  it('moves a project to its own window only when this window has no unsaved buffers for it', () => {
    expect(commandAvailability('window.openInNewWindow', ready)).toMatch(/unsaved changes stay in this window/)
    expect(commandAvailability('window.openInNewWindow', { ...ready, sessionDirty: false })).toBe(true)
    expect(commandAvailability('window.openInNewWindow', { ...ready, hasSession: false, sessionDirty: false })).toMatch(/project/)
    expect(commandAvailability('window.moveBack', ready)).toMatch(/already in the main window/)
  })

  it('limits a separate window to its own project and sends adOmnia panels to the main window', () => {
    const detached = { ...ready, detached: true }
    expect(commandAvailability('window.moveBack', detached)).toBe(true)
    expect(commandAvailability('window.openInNewWindow', detached)).toMatch(/single project/)
    for (const id of ['file.openProject', 'file.newProject', 'tools.services', 'tools.httpRequest', 'tools.plugins', 'view.apiWorkspaceSplit'] as const) {
      expect(commandAvailability(id, detached)).toMatch(/main adOmnia window/)
    }
    expect(commandAvailability('vcs.gitStudio', detached)).toBe(true)
    expect(commandAvailability('file.closeProject', detached)).toMatch(/Move the project back/)
    expect(commandAvailability('file.closeProject', ready)).toBe(true)
    expect(commandAvailability('file.closeProject', { ...ready, ownedElsewhere: true })).toMatch(/separate window/)
    expect(commandAvailability('run.run', detached)).toBe(true)
  })

  it('keeps project-independent commands always available', () => {
    const empty = { ...ready, hasSession: false }
    expect(commandAvailability('file.openProject', empty)).toBe(true)
    expect(commandAvailability('file.save', empty)).toMatch(/project/)
  })

  it('only allows stop while running and blocks tidy meanwhile', () => {
    expect(commandAvailability('run.stop', ready)).not.toBe(true)
    expect(commandAvailability('run.stop', { ...ready, running: true })).toBe(true)
    expect(commandAvailability('run.stopWorkspace', { ...ready, running: true })).toBe(true)
    expect(commandAvailability('go.tidy', { ...ready, running: true })).not.toBe(true)
  })

  it('reflects toggle state', () => {
    expect(commandChecked('view.toggleStructure', ready)).toBe(true)
    expect(commandChecked('view.toggleBottom', ready)).toBe(false)
    expect(commandChecked('go.trust', ready)).toBe(true)
  })

  it('gates semantic commands on a ready gopls and explains how to start it', () => {
    expect(commandAvailability('nav.usages', ready)).toBe(true)
    expect(commandAvailability('code.rename', { ...ready, lspState: 'starting' })).toMatch(/language server/)
    expect(commandAvailability('nav.findInFiles', { ...ready, lspState: 'stopped' })).toBe(true)
    expect(commandAvailability('go.lspStart', { ...ready, lspState: 'stopped', goplsAvailable: false })).toMatch(/Install gopls/)
    expect(commandAvailability('go.lspStart', { ...ready, lspState: 'stopped' })).toBe(true)
    expect(commandAvailability('go.lspRestart', { ...ready, goplsAvailable: false })).toMatch(/Install gopls/)
    expect(commandAvailability('go.lspRestart', { ...ready, goplsAvailable: false, authorized: false })).toMatch(/Trust/)
    expect(commandChecked('code.formatOnSave', ready)).toBe(true)
  })

  it('runs the linter only on trusted projects with a linter installed, even without gopls', () => {
    expect(commandAvailability('code.lint', { ...ready, lspState: 'stopped' })).toBe(true)
    expect(commandAvailability('code.lint', { ...ready, linterAvailable: false })).toMatch(/golangci-lint/)
    expect(commandAvailability('code.lint', { ...ready, authorized: false })).toMatch(/Trust/)
  })
})

it('opens reference header search with Ctrl+K and keeps Commit on Ctrl+Shift+K', () => {
 expect(commandForKey(key({ key: 'k', ctrlKey: true }))?.id).toBe('nav.searchEverywhere')
 expect(commandForKey(key({ key: 'K', ctrlKey: true, shiftKey: true }))?.id).toBe('vcs.commit')
})
