# Java class rename validation

Tested on Windows with the installed Eclipse JDT LS and `javac`. Automated service integration tests, plus one run of the native window on Windows: dialog, preview, tree, tabs and Save All on a public class, and the saved result compiles.

## Result

| Acceptance check | Result | Evidence |
| --- | --- | --- |
| Prepare rename | PASS | The dialog receives the selected identifier and its range (JDT LS answers with a plain range, now decoded). |
| Nested class rename | PASS | Declaration, constructors, imports, qualified references, class literals and dependent test source update across three files; the result compiles. |
| Public class rename | PASS | `Customer` → `Client` updates the references and renames `Customer.java` to `Client.java`; the result compiles. |
| Conflicting names | PASS | Refused before any change: a sibling type, field or method with the same signature, an enclosing type, a top-level type of the same package. Overloads, and names that exist only in another scope, are allowed. |
| Second rename with unsaved edits | PASS | `Token` → `AccessToken` → `AuthToken` uses the latest buffers; no stale references, compiles. |
| Rename right after an edit | PASS | JDT LS could still use the previous text and return wrong ranges (5 of 34 runs, more under load). The host waits for the diagnostics of the edited files and sends the text again if they do not come: 24 of 24 runs pass under load. |
| Second rename after the file moved | PASS | `Ledger` → `Journal` → `Diary` without saving in between; the file follows each time. |

Known limits: a clash between local variables or parameters is not refused, the editor diagnostics show it. Workspace Undo is not available for a change that renames a file. The file moves on disk when the change is applied, while the text stays unsaved until Save All.

The successful semantic rename also verifies that an unrelated `other.Customer`, string literals, and comments remain unchanged. Generating previews and performing the second rename in unsaved buffers leave the original Java source files unchanged on disk. JDT LS can normalize Eclipse project metadata during import; that metadata is excluded from the source-preservation assertion.

## Reproduce

Run from the repository root in PowerShell, with JDT LS already installed:

```powershell
$env:ADOMNIA_TEST_JAVA_TOOLS = Join-Path $env:APPDATA 'adomnia/goide/tools'
go test ./internal/codestudio -run '^TestJavaClassRenameWithRealJDTLS$' -count=1 -v -timeout 4m
```

Without the tools environment variable, or with `-short`, the real-server test is skipped. It uses isolated temporary projects and JDT workspaces, without Maven/Gradle dependency downloads.

Additional focused checks passed:

```powershell
go test ./internal/ide/langserver ./internal/ide/lsp -run 'TestRenameAndFormatProduceAPreview|TestWorkspaceChangeRejectsUnsafeEdits|Test.*WorkspaceEdit' -count=1 -v
go vet ./internal/codestudio

# From frontend/
npx vitest run src/components/code-studio/codeStudioWorkspaceEdits.test.ts src/components/code-studio/codeStudioWorkspaceEdits.transaction.test.ts src/components/code-studio/codeStudioRefactorings.test.ts
```

The frontend tests mock the editor and backend boundaries and do not establish native desktop behavior.
