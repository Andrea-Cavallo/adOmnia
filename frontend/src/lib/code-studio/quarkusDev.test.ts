import { describe, expect, it } from 'vitest'
import { isQuarkusDevCommand, quarkusDevLinks } from './quarkusDev'

describe('quarkusDev', () => {
  it('recognizes the dev mode of Maven, Gradle and the Quarkus CLI', () => {
    expect(isQuarkusDevCommand('mvnw.cmd quarkus:dev -Ddebug=5005')).toBe(true)
    expect(isQuarkusDevCommand('./gradlew :app:quarkusDev')).toBe(true)
    expect(isQuarkusDevCommand('quarkus dev')).toBe(true)
    expect(isQuarkusDevCommand('mvn quarkus:build')).toBe(false)
    expect(isQuarkusDevCommand('mvn spring-boot:run')).toBe(false)
  })

  it('builds the /q endpoints from the server URL', () => {
    expect(quarkusDevLinks('http://localhost:8080/')).toEqual({
      devUi: 'http://localhost:8080/q/dev-ui',
      health: 'http://localhost:8080/q/health',
      swaggerUi: 'http://localhost:8080/q/swagger-ui',
      openApi: 'http://localhost:8080/q/openapi?format=json',
    })
  })
})

describe('quarkus dev console', () => {
  it('takes the HTTP address, not the JDWP port printed first', async () => {
    const { firstLocalServerURL } = await import('./runServerURL')
    const output = [
      'Listening for transport dt_socket at address: 5005',
      '__  ____  __  _____   ___  __ ____  ______',
      '2026-12-17 08:00:00,000 INFO  [io.quarkus] (Quarkus Main Thread) app 1.0 on JVM (powered by Quarkus 3.17.0) started in 2.1s. Listening on: http://localhost:8080',
    ].join('\n')
    expect(firstLocalServerURL(output)).toBe('http://localhost:8080')
  })
})
