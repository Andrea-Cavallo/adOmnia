package java

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// The Java Debug Server opens `new ServerSocket(0, 1)`: every address, no option to change it, and whoever
// reaches that port can drive the debugger. The socket on which it waits for the launched JVM does the same.
// JDT LS therefore loads a copy of the plugin whose classes use the two loopback-only ones of loopback/. The copy is made on this machine from
// the verified download, which stays as it is; the two classes are compiled here with the compiler of JDT LS.
const (
	debugServerPackage = "com/microsoft/java/debug/plugin/internal/"
	loopbackBundleName = "adomnia-loopback-" + debugPluginName
)

// Both have the same length: the name can change inside descriptors without touching their sizes.
const (
	jdiListener      = "org/eclipse/jdi/internal/connect/SocketListeningConnectorImpl"
	loopbackListener = debugServerPackage + "LoopbackJdiConnector"
)

const loopbackCompileTimeout = time.Minute

//go:embed loopback/*.java
var loopbackSources embed.FS

type loopbackClasses struct{ serverSocket, jdiConnector []byte }

// compileLoopback is replaced by the tests that have no JDT LS.
var compileLoopback = compileLoopbackClasses

// compileLoopbackClasses compiles loopback/ against the JDI model of JDT LS, with the Java that runs JDT LS.
func compileLoopbackClasses(home, javaBinary string) (loopbackClasses, error) {
	compilers, _ := filepath.Glob(filepath.Join(home, "plugins", "org.eclipse.jdt.core.compiler.batch_*.jar"))
	models, _ := filepath.Glob(filepath.Join(home, "plugins", "org.eclipse.jdt.debug_*.jar"))
	if len(compilers) == 0 || len(models) == 0 {
		return loopbackClasses{}, errors.New("the compiler or the debug model of Eclipse JDT LS is missing: install it again")
	}
	work, err := os.MkdirTemp("", "adomnia-loopback-*")
	if err != nil {
		return loopbackClasses{}, err
	}
	defer func() { _ = os.RemoveAll(work) }() // temporary folder
	if err := os.CopyFS(work, loopbackSources); err != nil {
		return loopbackClasses{}, err
	}
	model := filepath.Join(work, "jdimodel.jar")
	if err := extractJdiModel(models[0], model); err != nil {
		return loopbackClasses{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), loopbackCompileTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, javaBinary, "-jar", compilers[0], "-source", "11", "-target", "11",
		"-g:none", "-proc:none", "-cp", model, "-d", work, filepath.Join(work, "loopback"))
	process.Configure(command, false)
	if output, err := command.CombinedOutput(); err != nil {
		return loopbackClasses{}, fmt.Errorf("compiling the loopback classes: %w: %s", err, bytes.TrimSpace(output))
	}
	classes := filepath.Join(work, filepath.FromSlash(debugServerPackage))
	serverSocket, socketErr := os.ReadFile(filepath.Join(classes, "LoopbackServerSocket.class"))
	jdiConnector, connectorErr := os.ReadFile(filepath.Join(classes, "LoopbackJdiConnector.class"))
	return loopbackClasses{serverSocket, jdiConnector}, errors.Join(socketErr, connectorErr)
}

func extractJdiModel(debugJar, target string) error {
	archive, err := zip.OpenReader(debugJar)
	if err != nil {
		return err
	}
	defer func() { _ = archive.Close() }() // read only
	model, err := archive.Open("jdimodel.jar")
	if err != nil {
		return err
	}
	defer func() { _ = model.Close() }() // read only
	content, err := io.ReadAll(model)
	if err != nil {
		return err
	}
	return os.WriteFile(target, content, 0o600)
}

// loopbackDebugBundle returns the loopback-only copy of the debug plugin, making it at the first use.
func loopbackDebugBundle(home, javaBinary string) (string, error) {
	target := filepath.Join(home, "bundles", loopbackBundleName)
	if info, err := os.Stat(target); err == nil && info.Mode().IsRegular() {
		return target, nil
	}
	classes, err := compileLoopback(home, javaBinary)
	if err != nil {
		return "", fmt.Errorf("could not limit the Java debugger to this computer: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".loopback-*")
	if err != nil {
		return "", fmt.Errorf("could not prepare the Java debugger: %w", err)
	}
	defer func() { _ = os.Remove(temporary.Name()) }() // already renamed on success
	if err := errors.Join(writeLoopbackPlugin(temporary, debugBundle(home), classes), temporary.Close()); err != nil {
		return "", fmt.Errorf("could not limit the Java debugger to this computer: %w", err)
	}
	if err := os.Rename(temporary.Name(), target); err != nil {
		return "", fmt.Errorf("could not prepare the Java debugger: %w", err)
	}
	return target, nil
}

func writeLoopbackPlugin(output io.Writer, source string, classes loopbackClasses) error {
	plugin, err := zip.OpenReader(source)
	if err != nil {
		return err
	}
	defer func() { _ = plugin.Close() }() // read only
	writer := zip.NewWriter(output)
	renamed, launcher := 0, false
	for _, file := range plugin.File {
		if isJarSignature(file.Name) {
			continue // the signature covers the original class
		}
		var class []byte
		count := 0
		switch file.Name {
		case debugServerPackage + "JavaDebugServer.class", debugServerPackage + "JavaDebugServer$1.class":
			class, count = useLoopbackSocket(readZipEntry(file))
		case debugServerPackage + "AdvancedLaunchingConnector.class":
			class = bytes.ReplaceAll(readZipEntry(file), []byte(jdiListener), []byte(loopbackListener))
			launcher = bytes.Contains(class, []byte(loopbackListener))
		default:
			if err := writer.Copy(file); err != nil {
				return err
			}
			continue
		}
		if err := writeZipEntry(writer, file.Name, class); err != nil {
			return err
		}
		renamed += count
	}
	if renamed != 4 { // the class and the type of the field, in both classes
		return fmt.Errorf("unexpected debug plugin: %d socket references instead of 4", renamed)
	}
	if !launcher {
		return errors.New("unexpected debug plugin: the launcher does not use the JDI listener")
	}
	return errors.Join(
		writeZipEntry(writer, debugServerPackage+"LoopbackServerSocket.class", classes.serverSocket),
		writeZipEntry(writer, loopbackListener+".class", classes.jdiConnector),
		writer.Close(),
	)
}

func isJarSignature(name string) bool {
	return strings.HasPrefix(name, "META-INF/") && (strings.HasSuffix(name, ".SF") || strings.HasSuffix(name, ".RSA"))
}

func writeZipEntry(writer *zip.Writer, name string, content []byte) error {
	entry, err := writer.Create(name)
	if err != nil {
		return err
	}
	_, err = entry.Write(content)
	return err
}

// useLoopbackSocket renames ServerSocket in the constants of a class: the class itself and the type of the
// field. Both, or the JVM refuses the class: a ServerSocket field is not a LoopbackServerSocket.
func useLoopbackSocket(class []byte) ([]byte, int) {
	count := 0
	for _, format := range []string{"%s", "L%s;"} {
		from := utf8Constant(fmt.Sprintf(format, "java/net/ServerSocket"))
		count += bytes.Count(class, from)
		class = bytes.ReplaceAll(class, from, utf8Constant(fmt.Sprintf(format, debugServerPackage+"LoopbackServerSocket")))
	}
	return class, count
}

func utf8Constant(text string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{1}, uint16(len(text))), text...) // 1 = CONSTANT_Utf8
}
