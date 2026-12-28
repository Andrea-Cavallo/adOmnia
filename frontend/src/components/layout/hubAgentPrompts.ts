import type { RecentRequest } from '@/lib/recentRequests'

export interface HubAgentPrompt {
  id: string
  label: string
  prompt: string
  /** Uses adOmnia tools that a read-only session refuses. */
  needsWrite: boolean
}

export interface HubAgentContext {
  project: string | null
  request: Pick<RecentRequest, 'method' | 'name' | 'url'> | null
  environment: string | null
  italian: boolean
}

const MAX_CONTEXT_CHARS = 300

/** Names and URLs come from imported files: no control character may reach the terminal as a key press. */
export function terminalSafe(text: string): string {
  // eslint-disable-next-line no-control-regex -- removing them is the point
  return text.replace(/[\u0000-\u001f\u007f-\u009f\u2028\u2029]+/g, ' ').trim()
}

/** The address without user info, query and fragment, which may carry tokens the agent does not need. */
function bareUrl(url: string): string {
  return url.split(/[?#]/)[0].replace(/^([a-z][\w+.-]*:\/\/)[^/@]*@/i, '$1')
}

/** Prompts for what the user was just doing: last request, open project, active environment. */
export function hubAgentPrompts({ project, request, environment, italian }: HubAgentContext): HubAgentPrompt[] {
  const say = (it: string, en: string) => (italian ? it : en)
  const prompts: HubAgentPrompt[] = []
  if (request?.url) {
    const target = `${request.method} ${bareUrl(request.url)}`.slice(0, MAX_CONTEXT_CHARS)
    const env = environment ? say(` L'environment attivo è "${environment}".`, ` The active environment is "${environment}".`) : ''
    prompts.push({
      id: 'stress', needsWrite: true,
      label: say('Stress test per questa API', 'Stress test this API'),
      prompt: say(
        `Preparami uno stress test per questa API: ${target}.${env} Usa i tool adomnia: scegli un preset con loadtest_presets, scrivi lo scenario .loadtest.json nel workspace, mostrami carico e soglie e, dopo la mia conferma, avvialo con stress_run così lo vedo nel Performance Lab.`,
        `Prepare a stress test for this API: ${target}.${env} Use the adomnia tools: pick a preset with loadtest_presets, write the .loadtest.json scenario in the workspace, show me load and gates and, once I confirm, start it with stress_run so I can watch it in the Performance Lab.`),
    })
    prompts.push({
      id: 'edge-cases', needsWrite: true,
      label: say('Casi limite in API Core', 'Edge cases in API Core'),
      prompt: say(
        `Proponi i casi limite e di errore da provare su ${target}, poi aggiungili ad API Core con app_upsert_request nella collection "Edge cases". Non inviare richieste.`,
        `Suggest the edge and error cases worth testing on ${target}, then add them to API Core with app_upsert_request in the collection "Edge cases". Do not send any request.`),
    })
  }
  if (project) {
    prompts.push({
      id: 'routes', needsWrite: false,
      label: say(`Rotte di ${project}`, `Routes of ${project}`),
      prompt: say(
        'Elenca le rotte HTTP di questo progetto con project_list_routes e dimmi quali non hanno validazione o test.',
        'List the HTTP routes of this project with project_list_routes and tell me which ones lack validation or tests.'),
    })
    prompts.push({
      id: 'database', needsWrite: true,
      label: say('Connessione al database', 'Database connection'),
      prompt: say(
        'Trova il database usato da questo progetto e prepara la connessione in Database Studio con database_prepare. Non leggere né mostrarmi password.',
        'Find the database this project uses and prepare its connection in Database Studio with database_prepare. Do not read or show me any password.'),
    })
  }
  prompts.push({
    id: 'docker', needsWrite: false,
    label: say('Container attivi', 'Running containers'),
    prompt: say(
      'Controlla i container con docker_containers e segnalami quelli fermi o non healthy, con la causa più probabile.',
      'Check the containers with docker_containers and point out the stopped or unhealthy ones, with the most likely cause.'),
  })
  return prompts.map((item) => ({ ...item, label: terminalSafe(item.label), prompt: terminalSafe(item.prompt) }))
}

/** A folder-trust question is on screen: a prompt plus Enter would answer it in the user's place. */
export function isTrustQuestion(screen: string): boolean {
  const tail = screen.trimEnd().split('\n').slice(-30).join('\n')
  return /\btrust\b/i.test(tail) && /\b(yes|enter to confirm|press enter)\b/i.test(tail)
}
