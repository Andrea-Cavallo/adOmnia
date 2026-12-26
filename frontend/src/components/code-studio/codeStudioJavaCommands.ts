import { runJavaToolCommand } from './codeStudioJavaToolCommands'
import { getRunSuggestions } from '@/lib/code-studio-api'
import { javaCounterpartPaths, javaGoalSuggestion, javaTargetAtLine, mavenModuleFor } from '@/lib/code-studio/javaCommands'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { usePomStore } from '@/stores/codeStudioPom'
import { studioToast } from '@/stores/codeStudioToast'
import { isBuildFile } from '@/lib/code-studio/pomInsights'
import type { CodeStudioCommandId } from './codeStudioCommands'
import { runCodeStudioEditorCommand } from './codeStudioEditorRegistry'
import { openJavaJdkDialog } from './CodeStudioJavaJdk'
import { openJavaDependencyTree } from './CodeStudioJavaTree'
import { openJavaOsgi, runOsgiBuild, runOsgiFramework } from './CodeStudioJavaOsgi'
import { exportOsgiBundles } from './CodeStudioJavaOsgiApps'
import { openFlowExplorer } from './CodeStudioFlowExplorer'
import { openJavaJvmMonitor } from './CodeStudioJavaJvm'
import { openSpringBeanGraph } from './CodeStudioSpringGraph'
import { openSpringEndpoints } from './CodeStudioSpringEndpoints'
import { openCamelRoutes } from './CodeStudioCamelRoutes'
import { openCamelDebug } from './CodeStudioCamelDebug'
import { useSpringStore } from '@/stores/codeStudioSpring'
import { jdtMainClasses } from '@/stores/codeStudioJavaMains'
import { findJavaTargets, type CodeStudioJavaRunTarget } from './codeStudioJavaTargets'

/** Toglie le barre finali (di entrambi i separatori) dalla coda: la regex `[\\/]+$` non è lineare. */
const withoutTrailingSeparators = (value: string): string => {
  let end = value.length
  while (end > 0 && (value[end - 1] === '/' || value[end - 1] === '\\')) end -= 1
  return value.slice(0, end)
}

const GOALS: Partial<Record<CodeStudioCommandId, string[]>> = {
  'java.mvnCompile': ['compile'],
  'java.mvnTest': ['test'],
  'java.quarkusNative': ['package', '-Pnative'],
  'java.mvnPackage': ['package'],
  'java.mvnCleanInstall': ['clean', 'install'],
}
const SPRING_GOALS = [['spring-boot:run'], ['bootRun'], ['quarkus:dev'], ['quarkusDev'], ['mn:run']]

/** Avvia un goal Maven/Gradle con il wrapper scelto dal backend, nell'unità che contiene il file attivo. */
async function runGoal(sessionId: string, activePath: string, goalSets: string[][]): Promise<void> {
  const suggestions = await getRunSuggestions(sessionId)
  for (const goals of goalSets) {
    const found = javaGoalSuggestion(suggestions, goals, activePath)
    if (!found) continue
    useCodeStudioLspStore.getState().showToolWindow('run')
    const { target, workingDirectory, programArguments } = found.configuration
    // oxlint-disable-next-line eslint/no-await-in-loop -- early exit: only the first matching goal runs
    await useCodeStudioStore.getState().startRun('command', { target, workingDirectory, programArguments: programArguments ?? [] })
    return
  }
  studioToast('No Maven or Gradle build found for this file (wrapper or mvn/gradle on PATH needed)', 'info')
}

async function openCounterpart(sessionId: string, document: GoIDEEditorDocument): Promise<void> {
  const root = useCodeStudioStore.getState().sessions.find((item) => item.id === sessionId)?.project.realPath
  const candidates = javaCounterpartPaths(document.document.relativePath)
  if (!root || candidates.length === 0) return studioToast('Open a Java file under src/main/java or src/test/java', 'info')
  const separator = root.includes('\\') ? '\\' : '/'
  for (const relative of candidates) {
    try {
      // oxlint-disable-next-line eslint/no-await-in-loop -- early exit: try candidates in order until one opens
      await useCodeStudioStore.getState().openDocument(`${withoutTrailingSeparators(root)}${separator}${relative.split('/').join(separator)}`)
      return
    } catch { /* il candidato non esiste: si prova il prossimo */ }
  }
  studioToast('No matching test or source file found', 'info')
}

/** Comandi del menu Java. `runTarget` è il percorso del ▶ del gutter, così menu e gutter fanno la stessa cosa. */
export function runJavaCommand(
  id: CodeStudioCommandId,
  sessionId: string | null,
  document: GoIDEEditorDocument | null,
  line: number,
  runTarget: (target: CodeStudioJavaRunTarget, action: 'run' | 'debug') => void,
): boolean {
  if (!id.startsWith('java.')) return false
  if (!sessionId) return true
  if (runJavaToolCommand(id, sessionId)) return true
  const activePath = document?.document.relativePath ?? ''
  const goals = GOALS[id]
  if (goals) { void runGoal(sessionId, activePath, [goals]); return true }
  switch (id) {
    case 'java.springBootRun': void runGoal(sessionId, activePath, SPRING_GOALS); return true
    case 'java.selectJdk': openJavaJdkDialog(sessionId); return true
    case 'java.jvmMonitor': openJavaJvmMonitor(sessionId); return true
    case 'java.osgi': openJavaOsgi(sessionId); return true
    case 'java.flowExplorer': openFlowExplorer(sessionId); return true
    case 'java.osgiBuild': runOsgiBuild(sessionId); return true
    case 'java.osgiRun': runOsgiFramework(sessionId); return true
    case 'java.osgiDebug': void useCodeStudioDebugStore.getState().startOsgi(sessionId); return true
    case 'java.osgiExport': void exportOsgiBundles(sessionId, false); return true
    case 'java.osgiExportP2': void exportOsgiBundles(sessionId, true); return true
    case 'java.springEndpoints': openSpringEndpoints(sessionId); void useSpringStore.getState().refresh(sessionId); return true
    case 'java.springBeanGraph': openSpringBeanGraph(sessionId); return true
    case 'java.camelRoutes': openCamelRoutes(sessionId); return true
    case 'java.camelDebug': openCamelDebug(sessionId); return true
    case 'java.dependencyTree': {
      const session = useCodeStudioStore.getState().sessions.find((item) => item.id === sessionId)
      const module = session ? mavenModuleFor(session.project.units ?? [], session.project.realPath, activePath) : null
      if (module === null) studioToast('The dependency tree needs a Maven module (pom.xml)', 'info')
      else openJavaDependencyTree(sessionId, module)
      return true
    }
    case 'java.optimizeImports': runCodeStudioEditorCommand('code.organizeImports'); return true
    case 'java.generate': runCodeStudioEditorCommand('code.generate'); return true
    case 'java.goToTest': if (document) void openCounterpart(sessionId, document); return true
    case 'java.runMain':
    case 'java.debugMain':
    case 'java.runTest':
    case 'java.debugTest': {
      const kind = id.endsWith('Main') ? 'java-main' : 'java-test'
      const target = document ? javaTargetAtLine(findJavaTargets(activePath, document.buffer, jdtMainClasses(sessionId)), kind, line) : null
      if (!target) studioToast(kind === 'java-main' ? 'No main method in this file' : 'No test method in this file', 'info')
      else runTarget(target, id.startsWith('java.debug') ? 'debug' : 'run')
      return true
    }
    case 'java.checkUpdates':
    case 'java.scanVulnerabilities': {
      if (!document || !isBuildFile(activePath)) { studioToast('Open a pom.xml or build.gradle first', 'info'); return true }
      const pom = usePomStore.getState()
      if (id === 'java.checkUpdates') void pom.checkUpdates(document.document.id, sessionId, document.buffer)
      else void pom.scanVulnerabilities(document.document.id, sessionId, document.document.path, activePath)
      return true
    }
  }
  return true
}
