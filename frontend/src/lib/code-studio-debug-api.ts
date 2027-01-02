import * as GoIDEBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import type {
  Breakpoint, BreakpointState, DebugFrame, DebugInstruction, DebugMemory, DebugRequest, DebugScope, DebugSessionInfo, DebugThread, DebugVariable,
  DelveInfo, EvaluateResult, Execution, ExceptionBreakpointSettings, ExceptionBreakpointsView, FileBreakpoints, FunctionBreakpoint, FunctionBreakpointSettings, FunctionBreakpointsView,
  GoroutineOverview, JavaDebugRequest, NativeDebugRequest, ProcessInfo, PythonDebugRequest, RustDebugRequest, WebDebugRequest,
} from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/codestudio/models'
import type { VerifyPreview, VerifyRequest, VerifyResult } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/golang/models'

export type GoIDEDebugRequest = DebugRequest
export type GoIDEDebugSession = DebugSessionInfo
export type GoIDEJavaDebugRequest = JavaDebugRequest
export type GoIDEPythonDebugRequest = PythonDebugRequest
export type GoIDERustDebugRequest = RustDebugRequest
export type GoIDENativeDebugRequest = NativeDebugRequest
export type GoIDEWebDebugRequest = WebDebugRequest
export type GoIDEVerifyPreview = VerifyPreview
export type GoIDEVerifyRequest = VerifyRequest
export type GoIDEVerifyResult = VerifyResult
/** Payload dell'evento debug.output (non esposto dai binding perché viaggia solo come evento). */
export interface GoIDEDebugOutput {
  debugId: string
  category: string
  text: string
}
export type GoIDEDebugThread = DebugThread
export type GoIDEDebugFrame = DebugFrame
export type GoIDEDebugInstruction = DebugInstruction
export type GoIDEDebugMemory = DebugMemory
export type GoIDEDebugScope = DebugScope
export type GoIDEDebugVariable = DebugVariable
export type GoIDEEvaluateResult = EvaluateResult
export type GoIDEBreakpoint = Breakpoint
export type GoIDEBreakpointState = BreakpointState
export type GoIDEFunctionBreakpoint = FunctionBreakpoint
export type GoIDEFunctionBreakpointSettings = FunctionBreakpointSettings
export type GoIDEFunctionBreakpoints = FunctionBreakpointsView
export type GoIDEExceptionBreakpointSettings = ExceptionBreakpointSettings
export type GoIDEExceptionBreakpoints = ExceptionBreakpointsView
export type GoIDEFileBreakpoints = FileBreakpoints
export type GoIDEDelveInfo = DelveInfo
export type GoIDEGoroutineOverview = GoroutineOverview
export type GoIDEGoroutine = GoroutineOverview['goroutines'][number]
export type GoIDEDebugStepAction = 'continue' | 'pause' | 'next' | 'stepIn' | 'stepOut'

export function detectGoIDEDelve(sessionId: string): Promise<DelveInfo> {
  return GoIDEBindings.DetectDelve(sessionId)
}

export function configureGoIDEDelve(sessionId: string, binary: string): Promise<void> {
  return GoIDEBindings.ConfigureDelve(sessionId, binary)
}

export function installGoIDEDelve(sessionId: string): Promise<Execution> {
  return GoIDEBindings.InstallDelve(sessionId, true)
}

export function startGoIDEDebug(request: DebugRequest): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartDebug(request)
}

/** Esegue una classe Java con `main` (▶ nel gutter): il comando Maven è nella console Run. */
export function startJavaMain(sessionId: string, relativeFile: string, mainClass: string): Promise<Execution> {
  return GoIDEBindings.StartJavaMain(sessionId, relativeFile, mainClass)
}

/** Debug di una classe Java con `main` (Java Debug Server dentro JDT LS); nessun Delve. */
export function startGoIDEJavaDebug(request: JavaDebugRequest): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartJavaDebug(request)
}

/** Debug dei bundle OSGi: Equinox con JDWP in attesa, il debugger Java vi si collega. */
export function startJavaOsgiDebug(sessionId: string, file = ''): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartJavaOsgiDebug(sessionId, file)
}

/** Debug di uno script, di un modulo o di test pytest con debugpy (serve nel progetto o nell'interprete). */
/** JVM Camel a cui collegare il route debugger: PID locale o URL JMX. */
export interface CamelDebugTarget { pid?: number; jmxUrl?: string; display?: string }

/** Collega il route debugger Camel (Camel Debug Adapter) a un'applicazione in esecuzione. */
export function startCamelDebug(sessionId: string, target: CamelDebugTarget): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartCamelDebug(sessionId, target)
}

export function startPythonDebug(request: PythonDebugRequest): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartPythonDebug(request)
}

/** Debug di un bin o di un example Cargo con CodeLLDB (installato in modo esplicito). */
export function startRustDebug(request: RustDebugRequest): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartRustDebug(request)
}

export function startNativeDebug(request: NativeDebugRequest): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartNativeDebug(request)
}

/** Il comando esatto che installerebbe il debugger del linguaggio (PHP, C/C++), per la conferma. */
export function previewDebuggerInstall(sessionId: string, language: string) {
  return GoIDEBindings.PreviewDebuggerInstall(sessionId, language)
}

/** Installa il debugger del linguaggio dopo la conferma, nella cartella strumenti di adOmnia. */
export function installDebugger(sessionId: string, language: string): Promise<Execution> {
  return GoIDEBindings.InstallDebugger(sessionId, language, true)
}

/** The command that would install a language's test runner (JUnit Console Launcher), for the confirmation. */
export function previewTestRunnerInstall(sessionId: string, language: string) {
  return GoIDEBindings.PreviewTestRunnerInstall(sessionId, language)
}

/** Installs a language's test runner in adOmnia's tools folder after the confirmation. */
export function installTestRunner(sessionId: string, language: string): Promise<Execution> {
  return GoIDEBindings.InstallTestRunner(sessionId, language, true)
}

/** Debug di un file JS/TS o di uno script del package manager con js-debug (installato in modo esplicito). */
export function startWebDebug(request: WebDebugRequest): Promise<DebugSessionInfo> {
  return GoIDEBindings.StartWebDebug(request)
}

/** Il comando esatto che installerebbe js-debug, per la conferma. */
export function previewWebDebuggerInstall(sessionId: string) {
  return GoIDEBindings.PreviewWebDebuggerInstall(sessionId)
}

/** Installa js-debug (release pinnata, SHA-256 verificato) dopo la conferma dell'utente. */
export function installWebDebugger(sessionId: string): Promise<Execution> {
  return GoIDEBindings.InstallWebDebugger(sessionId, true)
}

/** Il comando esatto che installerebbe CodeLLDB, per la conferma. */
export function previewRustDebuggerInstall(sessionId: string) {
  return GoIDEBindings.PreviewRustDebuggerInstall(sessionId)
}

/** Installa CodeLLDB (release pinnata, SHA-256 verificato) dopo la conferma dell'utente. */
export function installRustDebugger(sessionId: string): Promise<Execution> {
  return GoIDEBindings.InstallRustDebugger(sessionId, true)
}

export function stopGoIDEDebug(debugId: string): Promise<void> {
  return GoIDEBindings.StopDebug(debugId)
}

export function stepGoIDEDebug(debugId: string, action: GoIDEDebugStepAction, threadId: number): Promise<void> {
  return GoIDEBindings.DebugStep(debugId, action, threadId)
}

export function listGoIDEDebugThreads(debugId: string): Promise<DebugThread[]> {
  return GoIDEBindings.DebugThreads(debugId)
}

export function getGoIDEDebugStack(debugId: string, threadId: number): Promise<DebugFrame[]> {
  return GoIDEBindings.DebugStackTrace(debugId, threadId)
}

/** Tutte le goroutine della pausa corrente con stato, causa del blocco e origine (vista Concurrency). */
export function getGoIDEDebugGoroutines(debugId: string): Promise<GoroutineOverview> {
  return GoIDEBindings.DebugGoroutines(debugId)
}

export function getGoIDEDebugScopes(debugId: string, frameId: number): Promise<DebugScope[]> {
  return GoIDEBindings.DebugScopes(debugId, frameId)
}

export function getGoIDEDebugVariables(debugId: string, reference: number): Promise<DebugVariable[]> {
  return GoIDEBindings.DebugVariables(debugId, reference)
}

export function evaluateGoIDEDebug(debugId: string, expression: string, frameId: number, context: 'watch' | 'repl' | 'hover'): Promise<EvaluateResult> {
  return GoIDEBindings.DebugEvaluate(debugId, expression, frameId, context)
}

export function listGoIDEDebugSessions(sessionId: string): Promise<DebugSessionInfo[]> {
  return GoIDEBindings.ListDebugSessions(sessionId)
}

export function setGoIDEBreakpoints(sessionId: string, relativePath: string, breakpoints: Breakpoint[]): Promise<BreakpointState[]> {
  return GoIDEBindings.SetBreakpoints(sessionId, relativePath, breakpoints)
}

export function listGoIDEFunctionBreakpoints(sessionId: string): Promise<FunctionBreakpointsView> {
  return GoIDEBindings.ListFunctionBreakpoints(sessionId)
}

/** Breakpoint di funzione e "Stop on every panic" del progetto. */
export function setGoIDEFunctionBreakpoints(sessionId: string, settings: FunctionBreakpointSettings): Promise<FunctionBreakpointsView> {
  return GoIDEBindings.SetFunctionBreakpoints(sessionId, settings)
}

export function listGoIDEExceptionBreakpoints(sessionId: string): Promise<ExceptionBreakpointsView> {
  return GoIDEBindings.ListExceptionBreakpoints(sessionId)
}

/** Breakpoint su eccezione del progetto: i filtri sono i nomi del debug adapter (es. debugpy). */
export function setGoIDEExceptionBreakpoints(sessionId: string, settings: ExceptionBreakpointSettings): Promise<ExceptionBreakpointsView> {
  return GoIDEBindings.SetExceptionBreakpoints(sessionId, settings)
}

/** Run to Cursor: riprende il programma in pausa fino alla riga indicata. */
export function runGoIDEDebugToCursor(debugId: string, relativePath: string, line: number, threadId: number): Promise<void> {
  return GoIDEBindings.DebugRunToCursor(debugId, relativePath, line, threadId)
}

export function listGoIDEBreakpoints(sessionId: string): Promise<FileBreakpoints[]> {
  return GoIDEBindings.ListBreakpoints(sessionId)
}

export type GoIDEProcessInfo = ProcessInfo

/** Processi locali per Attach to Process (solo lettura). */
export function listGoIDEProcesses(): Promise<ProcessInfo[]> {
  return GoIDEBindings.ListProcesses()
}

/** Codice macchina attorno all'istruzione corrente del frame (DAP disassemble di Delve). */
export function getGoIDEDebugDisassembly(debugId: string, address: string, before = 12, after = 12): Promise<DebugInstruction[]> {
  return GoIDEBindings.DebugDisassemble(debugId, address, before, after)
}

/** Aggiunge o toglie lo scope "Registers" dalle variabili dei frame (dlv config showRegisters). */
export function showGoIDEDebugRegisters(debugId: string, show: boolean): Promise<void> {
  return GoIDEBindings.DebugShowRegisters(debugId, show)
}

/** Byte di memoria da un indirizzo (0x…) o dall'indirizzo di un'espressione (es. &buf[0]) nel frame. */
export function readGoIDEDebugMemory(debugId: string, location: string, length: number, frameId: number): Promise<DebugMemory> {
  return GoIDEBindings.DebugReadMemory(debugId, location, length, frameId)
}

/** The test that would run one Go function with the given values. Nothing runs. */
export function previewGoIDEVerification(sessionId: string, request: VerifyRequest): Promise<VerifyPreview> {
  return GoIDEBindings.PreviewVerification(sessionId, request)
}

/** Runs the confirmed test: same request and same source as the preview. Resolves also when it is stopped. */
export function runGoIDEVerification(sessionId: string, request: VerifyRequest, confirmedSource: string): Promise<VerifyResult> {
  return GoIDEBindings.RunVerification(sessionId, request, confirmedSource)
}

/** Resolves when the process and its temporary files are gone. */
export function stopGoIDEVerification(sessionId: string): Promise<void> {
  return GoIDEBindings.StopVerification(sessionId)
}
