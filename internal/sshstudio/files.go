package sshstudio

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

const maxTextFile = 2 << 20

// File is one entry of a folder on the server.
type File struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Dir      bool      `json:"dir"`
	Link     bool      `json:"link"`
	Size     int64     `json:"size"`
	Mode     string    `json:"mode"`
	Octal    string    `json:"octal"`
	Modified time.Time `json:"modified"`
}

// Listing is a folder of the server with its real path.
type Listing struct {
	Path  string `json:"path"`
	Files []File `json:"files"`
}

// TextFile is a file opened in the editor. Version is the content it was read with.
type TextFile struct {
	Path    string `json:"path"`
	Text    string `json:"text"`
	Version string `json:"version"`
}

func (m *Manager) sftp(id string) (*sftp.Client, *link, error) {
	l, err := m.link(id)
	if err != nil {
		return nil, nil, err
	}
	l.filesM.Lock()
	defer l.filesM.Unlock()
	if l.files == nil {
		files, err := sftp.NewClient(l.client.Client, sftp.UseConcurrentWrites(true))
		if err != nil {
			return nil, nil, fmt.Errorf("this server offers no file access (SFTP): %w", err)
		}
		l.files = files
		go func() { // the channel may end alone: the next request opens another
			_ = files.Wait()
			l.filesM.Lock()
			defer l.filesM.Unlock()
			if l.files == files {
				l.files = nil
			}
		}()
	}
	return l.files, l, nil
}

// List reads a folder; "" is the home folder. Folders come first.
func (m *Manager) List(id, folder string) (Listing, error) {
	c, _, err := m.sftp(id)
	if err != nil {
		return Listing{}, err
	}
	real, err := c.RealPath(cmp.Or(folder, "."))
	if err != nil {
		return Listing{}, err
	}
	entries, err := c.ReadDir(real)
	if err != nil {
		return Listing{}, fmt.Errorf("%s: %w", real, err)
	}
	listing := Listing{Path: real, Files: make([]File, 0, len(entries))}
	for _, entry := range entries {
		f := File{Name: entry.Name(), Path: path.Join(real, entry.Name()), Dir: entry.IsDir(), Size: entry.Size(),
			Mode: entry.Mode().String(), Octal: fmt.Sprintf("%03o", entry.Mode().Perm()), Modified: entry.ModTime()}
		if entry.Mode()&os.ModeSymlink != 0 {
			f.Link = true
			if target, err := c.Stat(f.Path); err == nil {
				f.Dir = target.IsDir()
			}
		}
		listing.Files = append(listing.Files, f)
	}
	slices.SortFunc(listing.Files, func(a, b File) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Name, b.Name))
	})
	return listing, nil
}

// MakeFolder creates one folder.
func (m *Manager) MakeFolder(id, folder string) error {
	c, _, err := m.sftp(id)
	if err != nil {
		return err
	}
	return c.Mkdir(folder)
}

// Rename moves a file or folder; it never replaces another one.
func (m *Manager) Rename(id, from, to string) error {
	c, _, err := m.sftp(id)
	if err != nil {
		return err
	}
	if _, err := c.Lstat(to); err == nil {
		return fmt.Errorf("%s already exists", to)
	}
	return c.Rename(from, to)
}

// Remove deletes files and whole folders. Links are removed, not followed.
func (m *Manager) Remove(id string, paths []string) error {
	c, _, err := m.sftp(id)
	if err != nil {
		return err
	}
	for _, name := range paths {
		if clean := path.Clean(name); clean == "/" || clean == "." || !path.IsAbs(clean) {
			return fmt.Errorf("%q cannot be deleted", name)
		}
		if err := c.RemoveAll(name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// SetMode changes the permissions, as in chmod 644.
func (m *Manager) SetMode(id, name string, mode uint32) error {
	if mode > 0o777 {
		return errors.New("enter three octal digits, like 644")
	}
	c, _, err := m.sftp(id)
	if err != nil {
		return err
	}
	return c.Chmod(name, os.FileMode(mode))
}

func version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readText(c *sftp.Client, name string) ([]byte, error) {
	f, err := c.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read only
	data, err := io.ReadAll(io.LimitReader(f, maxTextFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTextFile || !utf8.Valid(data) || slices.Contains(data, 0) {
		return nil, errors.New("only UTF-8 text files up to 2 MB open here: download it instead")
	}
	return data, nil
}

// ReadText opens a file for the editor.
func (m *Manager) ReadText(id, name string) (TextFile, error) {
	c, _, err := m.sftp(id)
	if err != nil {
		return TextFile{}, err
	}
	data, err := readText(c, name)
	return TextFile{Path: name, Text: string(data), Version: version(data)}, err
}

// ErrChanged: saving would lose what someone else wrote meanwhile.
var ErrChanged = errors.New("the file changed on the server after you opened it")

// WriteText saves the editor. It refuses to overwrite a newer version unless force is set.
func (m *Manager) WriteText(id string, file TextFile, force bool) (TextFile, error) {
	c, _, err := m.sftp(id)
	if err != nil {
		return file, err
	}
	if !force {
		if current, err := readText(c, file.Path); err != nil || version(current) != file.Version {
			return file, ErrChanged
		}
	}
	name := followLink(c, file.Path)
	part := path.Join(path.Dir(name), partName(name, int64(len(file.Text)), time.Now()))
	if err := writePart(c, part, file.Text); err != nil {
		_ = c.Remove(part) // the write error is the one to report
		return file, err
	}
	if err := install(c, part, name, 0o644); err != nil {
		_ = c.Remove(part)
		return file, err
	}
	file.Version = version([]byte(file.Text))
	return file, nil
}

func writePart(c *sftp.Client, part, text string) error {
	f, err := c.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := io.WriteString(f, text); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// followLink returns the file a link points to, so that replacing it keeps the link.
func followLink(c *sftp.Client, name string) string {
	if info, err := c.Lstat(name); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if real, err := c.RealPath(name); err == nil {
			return real
		}
	}
	return name
}

// install moves a complete file over name, with the owner and permissions of the file it replaces.
func install(c *sftp.Client, part, name string, mode os.FileMode) error {
	old, err := c.Stat(name)
	exists := err == nil
	if exists {
		mode = old.Mode().Perm()
		was, known := old.Sys().(*sftp.FileStat)
		if now, err := c.Stat(part); err == nil && known {
			if is, ok := now.Sys().(*sftp.FileStat); ok && (is.UID != was.UID || is.GID != was.GID) {
				if err := c.Chown(part, int(was.UID), int(was.GID)); err != nil && is.UID != was.UID {
					return fmt.Errorf("%s belongs to another user and its owner cannot be kept: %w", name, err)
				}
			}
		}
	}
	if err := c.Chmod(part, mode); err != nil {
		return err
	}
	if _, ok := c.HasExtension("posix-rename@openssh.com"); ok {
		return c.PosixRename(part, name)
	}
	if !exists {
		return c.Rename(part, name)
	}
	backup := part + ".old" // this server cannot replace in one step
	if err := c.Rename(name, backup); err != nil {
		return err
	}
	if err := c.Rename(part, name); err != nil {
		return errors.Join(err, c.Rename(backup, name))
	}
	return c.Remove(backup)
}
