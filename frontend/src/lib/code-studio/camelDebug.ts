/** Il connettore JMX che camel-debug apre di default: serve quando l'aggancio per PID non è possibile. */
export const CAMEL_DEBUG_JMX_URL = 'service:jmx:rmi:///jndi/rmi://localhost:1099/jmxrmi/camel'

interface JvmLike {
  pid: number
  mainClass: string
  args?: string
}

/** JVM di strumenti (language server Java, build daemon, debugger stesso): non sono applicazioni Camel. */
const TOOLING = /(org\.eclipse\.equinox\.launcher|jdt\.ls|camel-dap-server|GradleDaemon|GradleWrapperMain|sun\.tools\.jps|jdk\.jcmd|kotlin\.daemon|org\.jetbrains|idea|RemoteMavenServer)/i
/** Indizi di un'applicazione Camel: Quarkus dev (gira in `<app>-dev.jar`), Spring Boot, Camel Main, JBang. */
const LIKELY = /(-dev\.jar$|camel|quarkus|spring-boot|bootRun|JarLauncher)/i
/** I launcher Maven di `quarkus:dev` e `spring-boot:run` sono solo il genitore: l'applicazione gira in una JVM
 * figlia (`<app>-dev.jar`, o la main class del progetto per Spring Boot), quindi vanno in fondo alla lista. */
const LAUNCHER = /classworlds.*(quarkus:dev|spring-boot:run)|quarkusDev/i

/** Le JVM locali a cui ha senso collegarsi, prima quelle che sembrano applicazioni Camel. */
export function camelJvmCandidates<T extends JvmLike>(jvms: readonly T[]): { jvm: T; likely: boolean }[] {
  return jvms
    .filter((jvm) => !TOOLING.test(`${jvm.mainClass} ${jvm.args ?? ''}`))
    .map((jvm) => {
      const text = `${jvm.mainClass} ${jvm.args ?? ''}`.trim()
      const launcher = LAUNCHER.test(text)
      return { jvm, likely: LIKELY.test(text) && !launcher, rank: launcher ? 0 : Number(LIKELY.test(text)) + 1 }
    })
    .sort((left, right) => right.rank - left.rank || left.jvm.pid - right.jvm.pid)
    .map(({ jvm, likely }) => ({ jvm, likely }))
}

/** Il comando che avvia l'applicazione con il runtime del modulo, per il suggerimento dopo l'aggiunta di camel-debug. */
export function camelRunHint(modules: readonly { runtime: string }[]): string {
  const runtimes = new Set(modules.map((module) => module.runtime))
  const hints: string[] = []
  if (runtimes.has('quarkus')) hints.push('Quarkus: quarkus:dev')
  if (runtimes.has('spring-boot')) hints.push('Spring Boot: spring-boot:run')
  if (runtimes.has('main') || runtimes.has('core')) hints.push('Camel Main: mvn compile camel:run')
  return hints.join(' · ') || 'Run the application'
}
