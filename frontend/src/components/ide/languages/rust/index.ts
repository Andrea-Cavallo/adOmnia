import { rustDebugTargetOf } from '@/lib/code-studio/rustDebug'
import { rustLiveTemplates } from './liveTemplates'
import type { IdeLanguageContribution } from '../../languages'

/** ID del language adapter backend (`internal/languages/rust`). */
export const RUST_LANGUAGE_ID = 'rust'

/**
 * Rust (Cargo). L'adapter rileva crate e workspace, esegue (cargo run/build/check/example/bench,
 * RS-3) e serve l'editor con rust-analyzer (RS-4, installato esplicitamente via rustup e avviato
 * dal backend `lsp.ServerProvider`). `heavyFeatures` resta spento (è la taratura su gopls), ma
 * `semanticTokens`, `inlayHints` e `codeVision` sono accesi perché sono funzioni LSP generiche e
 * rust-analyzer le annuncia: `TestRealRustAnalyzerAnalysesWorkspace` verifica token semantici,
 * inlay hints, document symbols e references sul server vero (RS-4.5). Resta la prova visiva in app.
 */
export const RUST_LANGUAGE: IdeLanguageContribution = {
  id: RUST_LANGUAGE_ID,
  remoteDebug: true,
  liveTemplates: rustLiveTemplates,
  name: 'Rust',
  icon: 'rust',
  fileIcon: name => /^(cargo\.(toml|lock)|rust-toolchain(\.toml)?)$/.test(name) || name.endsWith('.rs') ? { kind: 'brand', slug: 'rust' } : undefined,
  runTemplates: [
    { language: 'rust', kind: 'bin', label: 'Rust binary', group: 'Rust' },
    { language: 'rust', kind: 'example', label: 'Rust example', group: 'Rust' },
    { language: 'rust', kind: 'build', label: 'Rust build', group: 'Rust' },
    { language: 'rust', kind: 'check', label: 'Rust check', group: 'Rust' },
  ],
  canDebugRun: config => rustDebugTargetOf(config) !== null,
  // CodeLLDB dichiara `rust_panic` come filtro DAP: ferma dove inizia un panic.
  exceptionFilters: [
    { filter: 'rust_panic', label: 'Rust panics', description: 'Stop where a panic starts unwinding.' },
  ],
  completionTriggerCharacters: [':'],
  menu: { id: 'rust', label: 'Rust' },
  menuHeaderCommand: 'rust.selectToolchain',
  editorLanguages: ['rust'],
  manifests: ['Cargo.toml'],
  lintsLikeBuild: true,
  languageServer: 'rust-analyzer',
  heavyFeatures: false,
  semanticTokens: true,
  inlayHints: true,
  codeVision: true,
  providedServer: true,
}
