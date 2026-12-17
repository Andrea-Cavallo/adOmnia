import { describe, expect, it } from 'vitest'
import { camelJvmCandidates, camelRunHint } from './camelDebug'

describe('camelDebug', () => {
  it('drops tooling JVMs and puts the likely Camel applications first', () => {
    const candidates = camelJvmCandidates([
      { pid: 30, mainClass: 'org.eclipse.equinox.launcher.Main', args: '-data jdtls' },
      { pid: 20, mainClass: 'demo.Other' },
      { pid: 10, mainClass: 'org.codehaus.plexus.classworlds.launcher.Launcher', args: 'compile camel:run' },
      { pid: 40, mainClass: 'org.springframework.boot.loader.launch.JarLauncher', args: '-jar camel-dap-server-1.10.0.jar' },
    ])
    expect(candidates.map(({ jvm, likely }) => `${jvm.pid}:${likely}`)).toEqual(['10:true', '20:false'])
  })

  it('points at the Quarkus dev JVM, not at its Maven launcher (seen on a real quarkus:dev)', () => {
    const candidates = camelJvmCandidates([
      { pid: 8548, mainClass: 'org.codehaus.plexus.classworlds.launcher.Launcher', args: '-B quarkus:dev -Dquarkus.analytics.disabled=true' },
      { pid: 30812, mainClass: 'C:/work/payments/target/payments-dev.jar' },
      { pid: 27508, mainClass: 'main.CamelJBang', args: 'run orders.camel.yaml' },
    ])
    expect(candidates.map(({ jvm, likely }) => `${jvm.pid}:${likely}`)).toEqual(['27508:true', '30812:true', '8548:false'])
  })

  it('puts the forked Spring Boot JVM before its Maven launcher (seen on a real spring-boot:run)', () => {
    const candidates = camelJvmCandidates([
      { pid: 11444, mainClass: 'org.codehaus.plexus.classworlds.launcher.Launcher', args: '-q -B spring-boot:run' },
      { pid: 34504, mainClass: 'demo.Application' },
    ])
    expect(candidates.map(({ jvm, likely }) => `${jvm.pid}:${likely}`)).toEqual(['34504:false', '11444:false'])
  })

  it('suggests the run command of each runtime', () => {
    expect(camelRunHint([{ runtime: 'quarkus' }, { runtime: 'main' }])).toBe('Quarkus: quarkus:dev · Camel Main: mvn compile camel:run')
    expect(camelRunHint([])).toBe('Run the application')
  })
})
