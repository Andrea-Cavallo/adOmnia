import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { JAVA_LANGUAGE_ID } from '.'

export type JavaLanguageCommandId =
  | 'java.runMain' | 'java.debugMain' | 'java.runTest' | 'java.debugTest' | 'java.springBootRun' | 'java.installTestLauncher' | 'java.installDecompiler'
  | 'java.mvnCompile' | 'java.mvnTest' | 'java.mvnPackage' | 'java.quarkusNative' | 'java.mvnCleanInstall'
  | 'java.optimizeImports' | 'java.goToTest' | 'java.generate'
  | 'java.checkUpdates' | 'java.scanVulnerabilities' | 'java.selectJdk' | 'java.dependencyTree' | 'java.osgi' | 'java.osgiBuild' | 'java.osgiRun' | 'java.osgiDebug' | 'java.osgiExport' | 'java.osgiExportP2' | 'java.flowExplorer' | 'java.jvmMonitor' | 'java.springEndpoints' | 'java.springBeanGraph' | 'java.camelRoutes' | 'java.camelDebug'

/** Work on a Remote SSH server too: see `CodeStudioCommand.remote`. */
const REMOTE = new Set<string>(['java.runMain', 'java.debugMain', 'java.runTest', 'java.debugTest', 'java.springBootRun', 'java.installTestLauncher', 'java.installDecompiler', 'java.mvnCompile', 'java.mvnTest', 'java.mvnPackage', 'java.mvnCleanInstall', 'java.quarkusNative', 'java.optimizeImports', 'java.generate', 'java.goToTest', 'java.selectJdk', 'java.dependencyTree'])
const requires = { language: JAVA_LANGUAGE_ID }

/** Comandi Java: tutti nel menu "Java" (come "Go" per Go), visibili solo se il backend registra Java. */
export const JAVA_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = ([
  { id: 'java.runMain', menu: 'java', label: 'Run Main Class', group: 'Run & Debug' },
  { id: 'java.debugMain', menu: 'java', label: 'Debug Main Class', group: 'Run & Debug' },
  { id: 'java.runTest', menu: 'java', label: 'Run Test at Cursor', group: 'Run & Debug' },
  { id: 'java.debugTest', menu: 'java', label: 'Debug Test at Cursor', group: 'Run & Debug' },
  { id: 'java.installTestLauncher', menu: 'java', label: 'Install JUnit Console Launcher (Ant, Eclipse)…', group: 'Build & Tools', subgroup: 'Install Tools' },
  { id: 'java.installDecompiler', menu: 'java', label: 'Install Java Decompiler (Vineflower)…', group: 'Build & Tools', subgroup: 'Install Tools' },
  { id: 'java.quarkusNative', menu: 'java', label: 'Build Quarkus Native (-Pnative)', group: 'Frameworks' },
  { id: 'java.springBootRun', menu: 'java', label: 'Run Application (Spring Boot, Quarkus, Micronaut)', group: 'Run & Debug' },
  { id: 'java.springEndpoints', menu: 'java', label: 'Spring Endpoints…', group: 'Frameworks', separatorBefore: true },
  { id: 'java.springBeanGraph', menu: 'java', label: 'Spring Bean Graph…', group: 'Frameworks' },
  { id: 'java.camelRoutes', menu: 'java', label: 'Camel Routes…', group: 'Frameworks' },
  { id: 'java.camelDebug', menu: 'java', label: 'Debug Camel Routes…', group: 'Frameworks' },
  { id: 'java.mvnCompile', menu: 'java', label: 'Build (compile)', group: 'Build & Tools', separatorBefore: true },
  { id: 'java.mvnTest', menu: 'java', label: 'Maven / Gradle: test', group: 'Build & Tools', subgroup: 'Maven / Gradle' },
  { id: 'java.mvnPackage', menu: 'java', label: 'Maven / Gradle: package', group: 'Build & Tools', subgroup: 'Maven / Gradle' },
  { id: 'java.mvnCleanInstall', menu: 'java', label: 'Maven / Gradle: clean install', group: 'Build & Tools', subgroup: 'Maven / Gradle' },
  { id: 'java.optimizeImports', menu: 'java', label: 'Optimize Imports', group: 'Code & OSGi', separatorBefore: true },
  { id: 'java.generate', menu: 'java', label: 'Generate…', group: 'Code & OSGi' },
  { id: 'java.goToTest', menu: 'java', label: 'Go to Test / Source', group: 'Code & OSGi' },
  { id: 'java.selectJdk', menu: 'java', label: 'Select JDK…', group: 'JDK & Security', separatorBefore: true },
  { id: 'java.dependencyTree', menu: 'java', label: 'Maven Dependency Tree…', group: 'Build & Tools' },
  { id: 'java.osgi', menu: 'java', label: 'OSGi Control Center…', group: 'Code & OSGi', subgroup: 'OSGi Bundles' },
  { id: 'java.flowExplorer', menu: 'java', label: 'Flow Explorer…', group: 'Frameworks' },
  { id: 'java.osgiBuild', menu: 'java', label: 'Build OSGi Bundles', group: 'Code & OSGi', subgroup: 'OSGi Bundles' },
  { id: 'java.osgiRun', menu: 'java', label: 'Run OSGi Bundles in Equinox', group: 'Code & OSGi', subgroup: 'OSGi Bundles' },
  { id: 'java.osgiDebug', menu: 'java', label: 'Debug OSGi Bundles in Equinox', group: 'Code & OSGi', subgroup: 'OSGi Bundles' },
  { id: 'java.osgiExport', menu: 'java', label: 'Export OSGi Bundles…', group: 'Code & OSGi', subgroup: 'OSGi Bundles' },
  { id: 'java.osgiExportP2', menu: 'java', label: 'Export OSGi Bundles as p2 Repository…', group: 'Code & OSGi', subgroup: 'OSGi Bundles' },
  { id: 'java.jvmMonitor', menu: 'java', label: 'JVM Monitor (heap, GC, JFR)…', group: 'JDK & Security' },
  { id: 'java.checkUpdates', menu: 'java', label: 'Check for Updates (pom.xml)', group: 'JDK & Security', separatorBefore: true },
  { id: 'java.scanVulnerabilities', menu: 'java', label: 'Scan Vulnerabilities (pom.xml)', group: 'JDK & Security' },
] satisfies ReadonlyArray<Omit<CodeStudioCommand, 'requires'>>).map((command) => ({ ...command, requires, remote: REMOTE.has(command.id) }))
