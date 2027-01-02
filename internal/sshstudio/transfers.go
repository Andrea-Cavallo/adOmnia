package sshstudio

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
)

// blockSize is how much is copied between two checks. Within a block the pieces may arrive in any order, so a
// resumed file starts again from the last block boundary that is surely complete.
const blockSize = 4 << 20

// States of a Transfer.
const (
	Queued    = "queued"
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// Transfer is a file or a whole folder on its way.
type Transfer struct {
	ID           string `json:"id"`
	ConnectionID string `json:"connectionId"`
	Name         string `json:"name"`
	Upload       bool   `json:"upload"`
	From         string `json:"from"`
	To           string `json:"to"`
	State        string `json:"state"`
	Error        string `json:"error,omitempty"`
	Size         int64  `json:"size"`
	Copied       int64  `json:"copied"`
	Skipped      int    `json:"skipped,omitempty"` // links and special files inside a folder
}

type transfer struct {
	Transfer
	cancel context.CancelFunc
	copied atomic.Int64
	part   string // unfinished file, kept to resume
	again  bool   // files already complete are not copied again
}

func (t *transfer) view() Transfer {
	view := t.Transfer
	view.Copied = t.copied.Load()
	return view
}

// Upload queues local files and folders for a folder of the server.
func (m *Manager) Upload(id string, locals []string, folder string) error {
	return m.enqueue(id, locals, func(from string) Transfer {
		name := filepath.Base(from)
		return Transfer{Name: name, Upload: true, From: from, To: path.Join(folder, name)}
	})
}

// Download queues files and folders of the server for a local folder.
func (m *Manager) Download(id string, remotes []string, folder string) error {
	for _, remote := range remotes {
		if err := localName(path.Base(remote)); err != nil {
			return err
		}
	}
	return m.enqueue(id, remotes, func(from string) Transfer {
		name := path.Base(from)
		return Transfer{Name: name, From: from, To: filepath.Join(folder, name)}
	})
}

// localName refuses names of the server that would leave the chosen folder or that this system cannot store.
func localName(name string) error {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) || (runtime.GOOS == "windows" && strings.ContainsAny(name, `<>:"|?*`)) {
		return fmt.Errorf("%q is not a valid file name on this computer", name)
	}
	return nil
}

func (m *Manager) enqueue(id string, sources []string, describe func(string) Transfer) error {
	if _, err := m.link(id); err != nil {
		return err
	}
	for _, source := range sources {
		t := &transfer{Transfer: describe(source), cancel: func() {}}
		t.ID, t.ConnectionID = rand.Text(), id
		m.mu.Lock()
		m.transfers = append(m.transfers, t)
		m.mu.Unlock()
		m.start(t)
	}
	return nil
}

// ResumeTransfer continues a transfer that stopped, from where it was.
func (m *Manager) ResumeTransfer(id string) error {
	t := m.transfer(id)
	if t == nil {
		return errors.New("this transfer no longer exists")
	}
	if _, err := m.link(t.ConnectionID); err != nil {
		return err
	}
	m.mu.Lock()
	stopped := t.State == Failed || t.State == Cancelled
	t.again = true
	m.mu.Unlock()
	if stopped {
		m.start(t)
	}
	return nil
}

// StopTransfer interrupts a transfer; what was copied is kept to resume it.
func (m *Manager) StopTransfer(id string) {
	t := m.transfer(id)
	if t == nil {
		return
	}
	m.mu.Lock()
	cancel := t.cancel
	m.mu.Unlock()
	cancel()
}

// DismissTransfer removes an ended transfer from the list, with its unfinished file.
func (m *Manager) DismissTransfer(id string) {
	t := m.transfer(id)
	m.mu.Lock()
	if t == nil || t.State == Queued || t.State == Running {
		m.mu.Unlock()
		return
	}
	m.transfers = slices.DeleteFunc(m.transfers, func(x *transfer) bool { return x == t })
	m.mu.Unlock()
	if t.part != "" {
		if !t.Upload {
			_ = os.Remove(t.part) // best effort: it is a leftover
		} else if c, _, err := m.sftp(t.ConnectionID); err == nil {
			_ = c.Remove(t.part)
		}
	}
	m.changed()
}

func (m *Manager) transfer(id string) *transfer {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := slices.IndexFunc(m.transfers, func(t *transfer) bool { return t.ID == id }); i >= 0 {
		return m.transfers[i]
	}
	return nil
}

func (m *Manager) start(t *transfer) {
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	t.cancel, t.State, t.Error, t.Size, t.Skipped = cancel, Queued, "", 0, 0
	m.mu.Unlock()
	t.copied.Store(0)
	m.changed()
	go func() {
		defer cancel()
		err := m.run(ctx, t)
		m.mu.Lock()
		switch {
		case ctx.Err() != nil:
			t.State = Cancelled
		case err != nil:
			t.State, t.Error = Failed, err.Error()
		default:
			t.State, t.part = Done, ""
		}
		m.mu.Unlock()
		m.changed()
	}()
}

type item struct {
	from, to string
	info     os.FileInfo
}

func (m *Manager) run(ctx context.Context, t *transfer) error {
	c, l, err := m.sftp(t.ConnectionID)
	if err != nil {
		return err
	}
	l.queue.Lock()
	defer l.queue.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	t.State = Running
	m.mu.Unlock()
	m.changed()
	items, err := m.plan(ctx, c, t)
	if err != nil {
		return err
	}
	progress := time.NewTicker(250 * time.Millisecond)
	defer progress.Stop()
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		for {
			select {
			case <-progress.C:
				m.changed()
			case <-finished:
				return
			}
		}
	}()
	for _, file := range items {
		if err := m.copyFile(ctx, c, t, file); err != nil {
			return fmt.Errorf("%s: %w", file.from, err)
		}
	}
	return nil
}

// plan creates the folders and lists the files to copy.
func (m *Manager) plan(ctx context.Context, c *sftp.Client, t *transfer) ([]item, error) {
	var items []item
	var size int64
	skipped := 0
	visit := func(from, to string, info os.FileInfo) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case info.IsDir() && t.Upload:
			return c.MkdirAll(to)
		case info.IsDir():
			return os.MkdirAll(to, 0o755) // #nosec G301 -- a folder the user downloads, like any other
		case !info.Mode().IsRegular():
			skipped++
			return nil
		}
		items = append(items, item{from, to, info})
		size += info.Size()
		return nil
	}
	err := t.walk(c, visit)
	m.mu.Lock()
	t.Size, t.Skipped = size, skipped
	m.mu.Unlock()
	return items, err
}

func (t *transfer) walk(c *sftp.Client, visit func(from, to string, info os.FileInfo) error) error {
	stat := c.Stat
	if t.Upload {
		stat = os.Stat
	}
	root, err := stat(t.From) // the chosen item itself may be a link
	if err != nil {
		return err
	}
	if !root.IsDir() {
		return visit(t.From, t.To, root)
	}
	if t.Upload {
		return filepath.Walk(t.From, func(name string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			inside, err := filepath.Rel(t.From, name)
			if err != nil {
				return err
			}
			return visit(name, path.Join(t.To, filepath.ToSlash(inside)), info)
		})
	}
	walker := c.Walk(strings.TrimSuffix(t.From, "/") + "/")
	for walker.Step() {
		if err := walker.Err(); err != nil {
			return err
		}
		inside := strings.Trim(strings.TrimPrefix(walker.Path(), strings.TrimSuffix(t.From, "/")), "/")
		if inside != "" {
			for part := range strings.SplitSeq(inside, "/") {
				if err := localName(part); err != nil {
					return err
				}
			}
		}
		if err := visit(walker.Path(), filepath.Join(t.To, filepath.FromSlash(inside)), walker.Stat()); err != nil {
			return err
		}
	}
	return nil
}

// partName belongs to one version of one file: if the original changes, the copy starts from zero.
func partName(from string, size int64, modified time.Time) string {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%s|%d|%d", from, size, modified.Unix())
	return fmt.Sprintf(".adomnia-%016x.part", h.Sum64())
}

// endpoint is the part of a file that local disk and SFTP have in common.
type endpoint interface {
	io.ReadWriteSeeker
	io.Closer
	Truncate(int64) error
	Stat() (os.FileInfo, error)
}

func (m *Manager) copyFile(ctx context.Context, c *sftp.Client, t *transfer, file item) error {
	local := !t.Upload
	to := file.to
	openFrom := func() (endpoint, error) { return os.Open(file.from) }
	statTo := c.Stat
	openPart := func(name string) (endpoint, error) { return c.OpenFile(name, os.O_RDWR|os.O_CREATE) }
	part := ""
	if local {
		openFrom = func() (endpoint, error) { return c.Open(file.from) }
		statTo = os.Stat
		openPart = func(name string) (endpoint, error) { return os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600) }
		part = filepath.Join(filepath.Dir(to), partName(file.from, file.info.Size(), file.info.ModTime()))
	} else {
		to = followLink(c, to)
		part = path.Join(path.Dir(to), partName(file.from, file.info.Size(), file.info.ModTime()))
	}
	if t.again {
		if have, err := statTo(to); err == nil && have.Size() == file.info.Size() && have.ModTime().Unix() == file.info.ModTime().Unix() {
			t.copied.Add(file.info.Size())
			return nil
		}
	}
	m.mu.Lock()
	t.part = part
	m.mu.Unlock()
	if err := copyPart(ctx, t, openFrom, func() (endpoint, error) { return openPart(part) }, file.info); err != nil {
		return err
	}
	if !local {
		if err := c.Chtimes(part, file.info.ModTime(), file.info.ModTime()); err != nil {
			return err
		}
		return install(c, part, to, file.info.Mode().Perm())
	}
	if err := os.Chtimes(part, file.info.ModTime(), file.info.ModTime()); err != nil {
		return err
	}
	if err := os.Chmod(part, file.info.Mode().Perm()|0o200); err != nil {
		return err
	}
	return os.Rename(part, to)
}

// copyPart fills the unfinished file and checks that the original did not change meanwhile.
func copyPart(ctx context.Context, t *transfer, openFrom, openPart func() (endpoint, error), want os.FileInfo) (err error) {
	from, err := openFrom()
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }() // read only
	part, err := openPart()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, part.Close()) }()
	if remote, ok := part.(*sftp.File); ok {
		if err := remote.Chmod(0o600); err != nil {
			return err
		}
	}
	info, err := part.Stat()
	if err != nil {
		return err
	}
	offset := resumeAt(info.Size(), want.Size())
	if err := part.Truncate(offset); err != nil {
		return err
	}
	if _, err := from.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	if _, err := part.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	t.copied.Add(offset)
	buffer := make([]byte, min(blockSize, want.Size()-offset+1))
	for total := offset; ; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, readErr := io.ReadFull(from, buffer)
		if _, err := part.Write(buffer[:n]); err != nil {
			return err
		}
		total += int64(n)
		t.copied.Add(int64(n))
		if readErr == nil {
			continue
		}
		if !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return readErr
		}
		now, err := from.Stat()
		if err != nil {
			return err
		}
		if total != want.Size() || now.Size() != want.Size() || !now.ModTime().Equal(want.ModTime()) {
			return errors.New("the original changed during the copy: start it again")
		}
		return nil
	}
}

// resumeAt is the last block boundary before the end of what was copied.
func resumeAt(have, want int64) int64 {
	if have <= 0 || have > want {
		return 0
	}
	return (have - 1) / blockSize * blockSize
}
