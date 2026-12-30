package codestudio

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestJavaClassRenameWithRealJDTLS exercises the production service against an installed
// server. A plain Eclipse project keeps the fixture offline and independent of Maven.
func TestJavaClassRenameWithRealJDTLS(t *testing.T) {
	tools := os.Getenv("ADOMNIA_TEST_JAVA_TOOLS")
	if tools == "" {
		t.Skip("set ADOMNIA_TEST_JAVA_TOOLS to use installed JDT LS")
	}
	if testing.Short() {
		t.Skip("starts a real Java language server and compiles the refactoring results")
	}
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Fatal("javac is required to validate class rename results")
	}
	files := javaClassRenameFixture()
	root := t.TempDir()
	for relative, content := range files {
		writeJavaRenameFile(t, root, relative, content)
	}
	service, _, session := startJavaDebugTestProject(t, root, tools)
	sessionID := string(session.ID)
	document, err := service.OpenDocument(sessionID, "src/model/Customer.java")
	if err != nil {
		t.Fatal(err)
	}
	documentID := string(document.Document.ID)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	line, column := positionOf(t, document.Content, "Customer {", 1)
	for {
		locations, lookupErr := service.Locations(ctx, sessionID, documentID, "definition", line, column)
		if lookupErr == nil && len(locations) > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("JDT LS did not resolve the fixture: %v", lookupErr)
		case <-time.After(300 * time.Millisecond):
		}
	}
	if output, err := compileJavaRenameFixture(ctx, javac, root); err != nil {
		t.Fatalf("original fixture does not compile: %v\n%s", err, output)
	}

	t.Run("prepare_rename_returns_the_selected_identifier", func(t *testing.T) {
		target, err := service.PrepareRename(ctx, sessionID, documentID, line, column)
		if err != nil {
			t.Fatal(err)
		}
		if target.Range.StartLine != line || target.Range.EndColumn-target.Range.StartColumn != len("Customer") || target.Placeholder != "Customer" {
			t.Fatalf("prepare rename lost the selected identifier: %+v", target)
		}
	})

	t.Run("nested_class_updates_imports_constructors_and_cross_file_usages", func(t *testing.T) {
		line, column := positionOf(t, document.Content, "Token {", 1)
		change, err := service.Rename(ctx, sessionID, documentID, line, column, "AccessToken")
		if err != nil {
			t.Fatal(err)
		}
		updated := javaRenamePreviewFiles(t, files, change)
		for relative, fragments := range map[string][]string{
			"src/model/Customer.java":     {"class AccessToken", "public AccessToken(", "new AccessToken("},
			"src/app/Consumer.java":       {"import model.Customer.AccessToken;", "new AccessToken(", "AccessToken.class"},
			"src/model/CustomerTest.java": {"Customer.AccessToken", "new Customer.AccessToken("},
		} {
			assertJavaRenameFragments(t, updated[relative], relative, fragments)
		}
		assertJavaRenameUnrelatedContent(t, updated)
		tree := writeJavaRenamePreview(t, root, change)
		if output, err := compileJavaRenameFixture(ctx, javac, tree); err != nil {
			t.Fatalf("nested class rename does not compile: %v\n%s", err, output)
		}
	})

	t.Run("public_class_keeps_filename_and_references_consistent", func(t *testing.T) {
		line, column := positionOf(t, document.Content, "Customer {", 1)
		change, err := service.Rename(ctx, sessionID, documentID, line, column, "Client")
		if err != nil {
			t.Fatal(err)
		}
		updated := javaRenamePreviewFiles(t, files, change)
		assertJavaRenameFragments(t, updated["src/app/Consumer.java"], "Consumer.java", []string{
			"import model.Client;", "import model.Client.Token;", "extends Client", "Client::new", "Client.class", "new model.Client(",
		})
		assertJavaRenameFragments(t, updated["src/model/CustomerTest.java"], "CustomerTest.java", []string{
			"new Client(", "Client.Token", "new Client.Token(",
		})
		assertJavaRenameUnrelatedContent(t, updated)
		tree := writeJavaRenamePreview(t, root, change)
		output, compileErr := compileJavaRenameFixture(ctx, javac, tree)
		if compileErr != nil {
			t.Fatalf("public class rename must also rename Customer.java to Client.java; generated code does not compile: %v\n%s", compileErr, output)
		}
		if _, err := os.Stat(filepath.Join(tree, "src/model/Client.java")); err != nil {
			t.Fatalf("renamed public class source file is missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(tree, "src/model/Customer.java")); !os.IsNotExist(err) {
			t.Fatalf("old public class source file must be removed: %v", err)
		}
	})

	t.Run("conflicting_class_name_does_not_produce_an_applicable_change", func(t *testing.T) {
		line, column := positionOf(t, document.Content, "Token {", 1)
		change, err := service.Rename(ctx, sessionID, documentID, line, column, "Existing")
		if err == nil && len(change.Files) != 0 {
			tree := writeJavaRenamePreview(t, root, change)
			output, compileErr := compileJavaRenameFixture(ctx, javac, tree)
			t.Fatalf("a duplicate nested class name produced an applicable refactoring (%d files); compile result: %v\n%s", len(change.Files), compileErr, output)
		}
	})

	t.Run("more_conflicts_are_refused_and_free_names_are_not", func(t *testing.T) {
		checkJavaRenameConflicts(ctx, t, service, sessionID)
	})

	t.Run("second_rename_uses_unsaved_buffers_without_stale_references", func(t *testing.T) {
		checkJavaSecondRename(ctx, t, service, sessionID, root, javac, document, files)
	})

	for relative, original := range files {
		// JDT LS may normalize its Eclipse project metadata while importing.
		if !strings.HasSuffix(relative, ".java") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil || string(content) != original {
			t.Errorf("rename preview modified the original file %s: %v", relative, err)
		}
	}

	// As the editor applies it: the file moves on disk, the new text stays an unsaved buffer.
	t.Run("a_renamed_file_can_be_renamed_again_before_saving", func(t *testing.T) {
		checkJavaRenameAfterMove(ctx, t, service, sessionID)
	})
}

func checkJavaRenameConflicts(ctx context.Context, t *testing.T, service *Service, sessionID string) {
	t.Helper()
	for _, item := range []struct{ relative, anchor, newName, clash string }{
		{"src/model/Customer.java", "Token {", "Customer", "Customer"},            // nested type named as its enclosing type
		{"src/model/Customer.java", "Customer {", "CustomerTest", "CustomerTest"}, // type of another file of the package
		{"src/model/Ledger.java", "alpha(int", "beta", "beta(int)"},               // same signature
		{"src/model/Ledger.java", "alpha(int", "gamma", ""},                       // an overload
		{"src/model/Ledger.java", "alpha(int", "total", ""},                       // a field may share the name
		{"src/model/Ledger.java", "total;", "count", "count"},                     // field taken
		{"src/model/Ledger.java", "Ledger {", "Token", ""},                        // Token exists only nested in Customer
		{"src/model/Ledger.java", "Ledger {", "Account", "Account"},               // package-private type of the same package
	} {
		opened, err := service.OpenDocument(sessionID, item.relative)
		if err != nil {
			t.Fatal(err)
		}
		line, column := positionOf(t, opened.Content, item.anchor, 1)
		change, err := service.Rename(ctx, sessionID, string(opened.Document.ID), line, column, item.newName)
		if item.clash == "" && (err != nil || len(change.Files) == 0) {
			t.Errorf("%s -> %s must be allowed: %v", item.anchor, item.newName, err)
		}
		if item.clash != "" && (err == nil || !strings.Contains(err.Error(), item.clash+" already exists")) {
			t.Errorf("%s -> %s must be refused, got %v", item.anchor, item.newName, err)
		}
	}
}

func checkJavaSecondRename(ctx context.Context, t *testing.T, service *Service, sessionID, root, javac string, document OpenDocument, files map[string]string) {
	t.Helper()
	documentID := string(document.Document.ID)
	line, column := positionOf(t, document.Content, "Token {", 1)
	first, err := service.Rename(ctx, sessionID, documentID, line, column, "AccessToken")
	if err != nil {
		t.Fatal(err)
	}
	updated := javaRenamePreviewFiles(t, files, first)
	for _, file := range first.Files {
		opened, err := service.OpenDocument(sessionID, file.RelativePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.UpdateDocumentBuffer(sessionID, string(opened.Document.ID), 2, file.NewContent); err != nil {
			t.Fatal(err)
		}
	}
	line, column = positionOf(t, updated["src/model/Customer.java"], "AccessToken {", 1)
	second, err := service.Rename(ctx, sessionID, documentID, line, column, "AuthToken")
	if err != nil {
		t.Fatal(err)
	}
	final := javaRenamePreviewFiles(t, updated, second)
	for _, relative := range []string{"src/model/Customer.java", "src/app/Consumer.java", "src/model/CustomerTest.java"} {
		if strings.Contains(final[relative], "AccessToken") || !strings.Contains(final[relative], "AuthToken") {
			t.Errorf("second rename left stale references in %s:\n%s", relative, final[relative])
		}
	}
	tree := writeJavaRenamePreview(t, root, second)
	if output, err := compileJavaRenameFixture(ctx, javac, tree); err != nil {
		t.Fatalf("second rename does not compile: %v\n%s", err, output)
	}
}

func checkJavaRenameAfterMove(ctx context.Context, t *testing.T, service *Service, sessionID string) {
	t.Helper()
	current := "Ledger"
	for _, next := range []string{"Journal", "Diary"} {
		opened, err := service.OpenDocument(sessionID, "src/model/"+current+".java")
		if err != nil {
			t.Fatal(err)
		}
		text := opened.Content
		if current != "Ledger" {
			text = strings.ReplaceAll(text, "class Ledger", "class "+current)
			if err := service.UpdateDocumentBuffer(sessionID, string(opened.Document.ID), 2, text); err != nil {
				t.Fatal(err)
			}
		}
		line, column := positionOf(t, text, current+" {", 1)
		change, err := service.Rename(ctx, sessionID, string(opened.Document.ID), line, column, next)
		for err != nil && ctx.Err() == nil { // JDT LS needs a moment to see the moved file
			time.Sleep(200 * time.Millisecond)
			change, err = service.Rename(ctx, sessionID, string(opened.Document.ID), line, column, next)
		}
		if err != nil || len(change.Files) != 1 || change.Files[0].RenamedTo != "src/model/"+next+".java" || !strings.Contains(change.Files[0].NewContent, "class "+next+" {") {
			t.Fatalf("%s -> %s = %+v, %v", current, next, change, err)
		}
		if err := service.MovePath(sessionID, change.Files[0].RelativePath, change.Files[0].RenamedTo); err != nil {
			t.Fatal(err)
		}
		if err := service.CloseDocument(sessionID, string(opened.Document.ID)); err != nil {
			t.Fatal(err)
		}
		current = next
	}
}

func javaClassRenameFixture() map[string]string {
	return map[string]string{
		".project":   `<projectDescription><name>ClassRenameFixture</name><buildSpec><buildCommand><name>org.eclipse.jdt.core.javabuilder</name></buildCommand></buildSpec><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`,
		".classpath": `<classpath><classpathentry kind="src" path="src"/><classpathentry kind="con" path="org.eclipse.jdt.launching.JRE_CONTAINER"/><classpathentry kind="output" path="bin"/></classpath>`,
		"src/model/Customer.java": `package model;
public class Customer {
 public Customer() {}
 public Customer copy() { return new Customer(); }
 public static class Token {
  public Token() {}
  public Token copy() { return new Token(); }
 }
 public static class Existing {}
}
`,
		"src/app/Consumer.java": `package app;
import model.Customer;
import model.Customer.Token;
import java.util.List;
import java.util.function.Supplier;
public class Consumer extends Customer {
 private Customer field = new Customer();
 private List<Customer> values;
 private Customer[] array;
 private Supplier<Customer> factory = Customer::new;
 private Class<?> type = Customer.class;
 private Token token = new Token();
 private Class<?> tokenType = Token.class;
 private model.Customer qualified = new model.Customer();
 private other.Customer unrelated = new other.Customer();
 // Customer Token must stay unchanged in this comment.
 private String label = "Customer Token";
}
`,
		"src/model/CustomerTest.java": `package model;
public class CustomerTest {
 public void check() {
  Customer customer = new Customer().copy();
  Customer.Token token = new Customer.Token().copy();
  if (customer == null || token == null) throw new AssertionError();
 }
}
`,
		"src/model/Ledger.java": `package model;
public class Ledger {
 private int total;
 private int count;
 int alpha(int value) { return value + total; }
 int beta(int value) { return value + count; }
 int gamma(String value) { return value.length(); }
}
class Account {}
`,
		"src/other/Customer.java": "package other;\npublic class Customer {}\n",
	}
}

func javaRenamePreviewFiles(t *testing.T, original map[string]string, change WorkspaceChange) map[string]string {
	t.Helper()
	updated := make(map[string]string, len(original))
	maps.Copy(updated, original)
	if len(change.Files) < 3 {
		t.Fatalf("expected declaration and both dependent files in preview, got %+v", change.Files)
	}
	for _, file := range change.Files {
		if original[file.RelativePath] != file.OriginalContent {
			t.Fatalf("preview source mismatch in %s", file.RelativePath)
		}
		updated[file.RelativePath] = file.NewContent
	}
	return updated
}

func assertJavaRenameFragments(t *testing.T, content, relative string, fragments []string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(content, fragment) {
			t.Errorf("%s is missing %q after rename:\n%s", relative, fragment, content)
		}
	}
}

func assertJavaRenameUnrelatedContent(t *testing.T, updated map[string]string) {
	t.Helper()
	if updated["src/other/Customer.java"] != javaClassRenameFixture()["src/other/Customer.java"] {
		t.Error("an unrelated class with the same name was changed")
	}
	assertJavaRenameFragments(t, updated["src/app/Consumer.java"], "Consumer.java", []string{
		"new other.Customer()", "// Customer Token must stay unchanged in this comment.", `"Customer Token"`,
	})
}

func writeJavaRenameFile(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeJavaRenamePreview(t *testing.T, root string, change WorkspaceChange) string {
	t.Helper()
	tree := copyTree(t, root)
	for _, file := range change.Files {
		writeJavaRenameFile(t, tree, file.RelativePath, file.NewContent)
		if file.RenamedTo != "" {
			if err := os.Rename(filepath.Join(tree, filepath.FromSlash(file.RelativePath)), filepath.Join(tree, filepath.FromSlash(file.RenamedTo))); err != nil {
				t.Fatal(err)
			}
		}
	}
	return tree
}

func compileJavaRenameFixture(ctx context.Context, javac, root string) ([]byte, error) {
	arguments := []string{"-encoding", "UTF-8", "-d", filepath.Join(root, "compiled")}
	var sources []string
	err := filepath.WalkDir(filepath.Join(root, "src"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && filepath.Ext(path) == ".java" {
			sources = append(sources, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(sources)
	command := exec.CommandContext(ctx, javac, append(arguments, sources...)...)
	command.Dir = root
	return command.CombinedOutput()
}
