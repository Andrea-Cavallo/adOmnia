package mcpsetup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	keptBackups    = 10
	installTimeout = 15 * time.Minute
	pendingFile    = "first-run"
	restoredSuffix = ".restored"
)

// Status says what the setup would do to one client. Nothing has been changed yet.
type Status struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	File      string `json:"file"`
	// Before and After are the adOmnia entry now (empty when missing) and after the setup.
	Before string `json:"before"`
	After  string `json:"after"`
	// Others are further entries that also run adOmnia: the setup never removes them.
	Others []string `json:"others"`
	// Problem is why adOmnia cannot edit the file; the manual instructions still work.
	Problem string `json:"problem"`
	// Install is the command that installs a missing client, empty when adOmnia has none.
	Install    string `json:"install"`
	Download   string `json:"download"`
	CanRestore bool   `json:"canRestore"`
}

// Overview is the state of this computer.
type Overview struct {
	Executable string `json:"executable"`
	// Warning tells about an executable that may move, which would break the configured clients.
	Warning string   `json:"warning"`
	Clients []Status `json:"clients"`
}

// Step is one phase of a setup, in order; the first one with an error is the last.
type Step struct {
	ID     string `json:"id"` // install, configure, connect, tools, view
	Detail string `json:"detail"`
	Error  string `json:"error"`
}

// Setup configures the clients to start executable. Copies of their files go in folder.
type Setup struct {
	executable func() (string, error)
	folder     string
	clients    []client
	mu         sync.Mutex
}

// New returns the setup. fresh marks a new installation, whose user has not seen the guide yet.
func New(executable func() (string, error), folder string, fresh bool) *Setup {
	s := &Setup{executable: executable, folder: folder, clients: clients()}
	if fresh && os.MkdirAll(folder, 0o700) == nil {
		_ = os.WriteFile(filepath.Join(folder, pendingFile), nil, 0o600) // best effort: the guide is also in Settings
	}
	return s
}

// FirstRun reports a new installation whose user has not answered the guide.
func (s *Setup) FirstRun() bool { return fileExists(filepath.Join(s.folder, pendingFile)) }

// Answered ends the first-run question.
func (s *Setup) Answered() error {
	err := os.Remove(filepath.Join(s.folder, pendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Overview inspects the clients without changing anything.
func (s *Setup) Overview(write bool) (Overview, error) {
	executable, err := s.executable()
	if err != nil {
		return Overview{}, err
	}
	overview := Overview{Executable: executable, Warning: movableWarning(executable), Clients: make([]Status, 0, len(s.clients))}
	for _, item := range s.clients {
		overview.Clients = append(overview.Clients, s.status(item, executable, write))
	}
	return overview, nil
}

func movableWarning(executable string) string {
	temporary := strings.ToLower(filepath.Clean(os.TempDir())) + string(filepath.Separator)
	lower := strings.ToLower(executable)
	if strings.HasPrefix(lower, temporary) || strings.Contains(lower, "apptranslocation") || strings.HasPrefix(executable, "/tmp/.mount_") {
		return "adOmnia runs from a temporary folder. Move it to its final folder first: the clients start it from there."
	}
	return ""
}

func serverCommand(executable string, write bool) []string {
	if write {
		return []string{executable, "mcp", "--write"}
	}
	return []string{executable, "mcp"}
}

func (s *Setup) status(item client, executable string, write bool) Status {
	status := Status{ID: item.id, Name: item.name, Installed: item.installed(), Download: item.download, Others: []string{}, CanRestore: s.latestBackup(item.id) != ""}
	if !status.Installed && item.tool != "" {
		if plan, err := systemtool.InstallPlan(item.tool); err == nil {
			status.Install = plan.Command
		}
	}
	change, err := plan(item, serverCommand(executable, write))
	status.File = change.file
	if err != nil {
		status.Problem = err.Error()
		return status
	}
	status.Before, status.After = change.before, change.after
	status.Others = append(status.Others, change.others...)
	return status
}

// change is the edit of one configuration file.
type change struct {
	file, name    string
	exists        bool
	data          []byte
	before, after string
	others        []string
}

func plan(item client, server []string) (change, error) {
	file, err := item.file()
	if err != nil {
		return change{}, err
	}
	next := change{file: file}
	if next.data, err = os.ReadFile(file); err != nil && !errors.Is(err, os.ErrNotExist) { // #nosec G304 -- the client's own configuration file
		return next, err
	}
	next.exists = err == nil
	servers, err := item.format.list(next.data)
	if err != nil {
		return next, err
	}
	current, others := find(servers)
	next.name, next.before, next.others = serverName, current.text, others
	if current.name != "" {
		next.name = current.name
	}
	next.after, err = item.format.build(next.name, current.text, server)
	return next, err
}

func (s *Setup) client(id string) (client, error) {
	index := slices.IndexFunc(s.clients, func(item client) bool { return item.id == id })
	if index < 0 {
		return client{}, fmt.Errorf("unknown client %q", id)
	}
	return s.clients[index], nil
}

// Apply installs a missing client, configures it and checks the connection. It is safe to repeat: a
// client already configured is only checked.
func (s *Setup) Apply(id string, write bool) ([]Step, error) {
	item, err := s.client(id)
	if err != nil {
		return nil, err
	}
	executable, err := s.executable()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	server := serverCommand(executable, write)
	var steps []Step
	done := func(id, detail string, err error) bool {
		step := Step{ID: id, Detail: detail}
		if err != nil {
			step.Error = err.Error()
		}
		steps = append(steps, step)
		return err == nil
	}
	if !item.installed() {
		if detail, err := install(item); !done("install", detail, err) {
			return steps, nil
		}
	}
	if detail, err := s.configure(item, server); !done("configure", detail, err) {
		return steps, nil
	}
	check(server, done)
	return steps, nil
}

func install(item client) (string, error) {
	if item.tool == "" {
		return "", fmt.Errorf("install %s from %s, then retry", item.name, item.download)
	}
	plan, err := systemtool.InstallPlan(item.tool)
	if err != nil {
		return "", fmt.Errorf("adOmnia cannot install %s here: get it from %s, then retry", item.name, item.download)
	}
	ctx, cancel := context.WithTimeout(context.Background(), installTimeout)
	defer cancel()
	if output, err := procutil.CommandContext(ctx, plan.Executable, plan.Arguments...).CombinedOutput(); err != nil {
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		return "", fmt.Errorf("%s: %w: %s", plan.Command, err, strings.TrimSpace(lines[len(lines)-1]))
	}
	if !item.installed() {
		return "", fmt.Errorf("%s ended, but %s is not on PATH yet: restart adOmnia and retry", plan.Command, item.name)
	}
	return plan.Command, nil
}

// configure writes the entry, after copying the file, and reads it back.
func (s *Setup) configure(item client, server []string) (string, error) {
	next, err := plan(item, server)
	if err != nil {
		return "", err
	}
	if next.before == next.after {
		return next.file, nil
	}
	data, err := item.format.put(next.data, next.name, next.after)
	if err != nil {
		return "", err
	}
	if err := s.backup(item.id, next.data); err != nil {
		return "", fmt.Errorf("the configuration was not changed because its copy failed: %w", err)
	}
	if err := replace(next, data); err != nil {
		return "", err
	}
	written, err := plan(item, server)
	if err != nil {
		return "", err
	}
	if written.before == "" || written.before != written.after {
		return "", fmt.Errorf("%s changed the file meanwhile: close it and retry", item.name)
	}
	return next.file, nil
}

// replace writes data only if the client did not touch the file since it was read.
func replace(read change, data []byte) error {
	mode := os.FileMode(0o600)
	if info, err := os.Stat(read.file); err == nil {
		mode = info.Mode().Perm()
	} else if err := os.MkdirAll(filepath.Dir(read.file), 0o700); err != nil {
		return err
	}
	now, err := os.ReadFile(read.file) // #nosec G304 -- the client's own configuration file
	if err != nil && (read.exists || !errors.Is(err, os.ErrNotExist)) {
		return err
	}
	if !bytes.Equal(now, read.data) {
		return errors.New("the file changed while adOmnia was editing it: retry")
	}
	return fileio.AtomicWriteFile(read.file, data, mode)
}

// Restore puts back the adOmnia entry as it was before the last change; other later edits stay.
func (s *Setup) Restore(id string) error {
	item, err := s.client(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := s.latestBackup(id)
	if copied == "" {
		return errors.New("there is no copy to restore")
	}
	data, err := os.ReadFile(copied) // #nosec G304 -- adOmnia's own copy
	if err != nil {
		return err
	}
	servers, err := item.format.list(data)
	if err != nil {
		return err
	}
	old, _ := find(servers)
	now, err := plan(item, []string{"adomnia", "mcp"})
	if err != nil {
		return err
	}
	name := now.name
	if old.name != "" {
		name = old.name
	}
	restored, err := item.format.put(now.data, name, old.text)
	if err != nil {
		return err
	}
	if err := replace(now, restored); err != nil {
		return err
	}
	return os.Rename(copied, copied+restoredSuffix)
}

// backup keeps the whole file: it may hold credentials, so only this user can read it.
func (s *Setup) backup(id string, data []byte) error {
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return err
	}
	name := id + "_" + time.Now().UTC().Format("20060102T150405.000000000") + ".bak"
	if err := os.WriteFile(filepath.Join(s.folder, name), data, 0o600); err != nil {
		return err
	}
	kept := s.backups(id, "*")
	for len(kept) > keptBackups {
		_ = os.Remove(kept[0]) // best effort: an old copy that stays does no harm
		kept = kept[1:]
	}
	return nil
}

func (s *Setup) backups(id, suffix string) []string {
	found, err := filepath.Glob(filepath.Join(s.folder, id+"_*.bak"+suffix))
	if err != nil {
		return nil
	}
	slices.Sort(found)
	return found
}

func (s *Setup) latestBackup(id string) string {
	found := s.backups(id, "")
	if len(found) == 0 {
		return ""
	}
	return found[len(found)-1]
}
