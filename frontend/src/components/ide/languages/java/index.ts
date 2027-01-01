import { javaDebugTargetOf } from '@/lib/code-studio/javaDebug'
import { javaLiveTemplates } from './liveTemplates'
import { javaRunTemplates } from './runTemplates'
import type { IdeLanguageContribution, IdeMenuContext, IdeMenuUnit } from '../../languages'

/** ID del language adapter backend (`internal/languages/java`). */
export const JAVA_LANGUAGE_ID = 'java'

const BUILD_GROUP = 'Maven / Gradle'
const BUILD_SECTION = 'Build & Tools'

/** A Maven or Gradle project puts its build commands first, named after the tool it uses. */
export function javaMenuContext(units: readonly IdeMenuUnit[]): IdeMenuContext {
  const manifests = units.filter((unit) => unit.language === JAVA_LANGUAGE_ID).map((unit) => (unit.manifest ?? '').replace(/\\/g, '/').split('/').pop() ?? '')
  const maven = manifests.includes('pom.xml')
  const gradle = manifests.some((name) => /^(build|settings)\.gradle(\.kts)?$/.test(name))
  if (!maven && !gradle) return {}
  const label = maven && gradle ? 'Maven & Gradle' : maven ? 'Maven' : 'Gradle'
  // The build commands are expanded in their section, so the section carries the tool's name.
  return { labels: { [BUILD_GROUP]: label, [BUILD_SECTION]: label }, promote: [BUILD_GROUP] }
}

/**
 * Java (Maven e Gradle) con Eclipse JDT LS, installato dopo conferma nella cartella strumenti di
 * adOmnia (`lsp.ServerProvider` dell'adapter). Code Vision è accesa (usi + autore git, dagli stessi
 * document symbols e references di gopls), i marcatori I↓ contano sottotipi e override. Gli inlay
 * hints restano spenti: JDT LS 1.60 non applica la preferenza nel nostro client, quindi il toggle
 * sarebbe un pulsante che non fa nulla.
 */
export const JAVA_LANGUAGE: IdeLanguageContribution = {
  id: JAVA_LANGUAGE_ID,
  remoteDebug: true,
  liveTemplates: javaLiveTemplates,
  name: 'Java',
  icon: 'openjdk',
  fileIcon: name => name.endsWith('.java') ? { kind: 'java' }
    : name === 'pom.xml' ? { kind: 'brand', slug: 'apachemaven' }
    : /^(build|settings)\.gradle(\.kts)?$/.test(name) || /^gradlew(\.bat)?$/.test(name) ? { kind: 'brand', slug: 'gradle' } : undefined,
  runTemplates: javaRunTemplates,
  canDebugRun: config => javaDebugTargetOf(config) !== null,
  editorLanguages: ['java'],
  languageServer: 'Eclipse JDT LS',
  heavyFeatures: false,
  semanticTokens: true,
  codeVision: true,
  implementationMarkers: true,
  providedServer: true,
  menu: { id: 'java', label: 'Java' },
  menuHeaderCommand: 'java.selectJdk',
  menuContext: javaMenuContext,
}
