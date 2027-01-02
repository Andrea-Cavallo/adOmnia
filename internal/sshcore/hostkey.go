package sshcore

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// hostKeys decides whether the key of one server is trusted.
type hostKeys struct {
	address string // host:port as known_hosts names it
	pinned  string // fingerprint that replaces known_hosts
	save    string // file a confirmed key is added to
	check   ssh.HostKeyCallback
	confirm func(text string) bool // nil: an unknown key is refused
	failure error                  // why the key was refused
}

func newHostKeys(e Effective, address, pinned string) (*hostKeys, error) {
	if e.hostKeyAlias != "" {
		address = net.JoinHostPort(e.hostKeyAlias, "22")
	}
	k := &hostKeys{address: address, pinned: strings.TrimSpace(pinned), save: e.KnownHostsFile}
	if k.pinned != "" {
		return k, nil
	}
	files := slices.DeleteFunc(slices.Clone(e.knownHosts), func(file string) bool {
		info, err := os.Stat(file)
		return err != nil || info.IsDir()
	})
	check, err := knownhosts.New(files...)
	if err != nil {
		return nil, fmt.Errorf("cannot read known_hosts: %w", err)
	}
	k.check = check
	return k, nil
}

// algorithms lists first the key types already trusted for this server: it may have several keys, and
// another one of them would look like an unknown server. Host certificates are offered only where
// known_hosts trusts an authority. nil keeps the default order.
func (k *hostKeys) algorithms() []string {
	if k.check == nil {
		return nil
	}
	var known *knownhosts.KeyError
	if !errors.As(k.check(k.address, &net.TCPAddr{}, noKey{}), &known) {
		return nil
	}
	supported := append(ssh.SupportedAlgorithms().HostKeys, ssh.KeyAlgoRSA)
	isCert := func(name string) bool { return strings.Contains(name, "-cert-") }
	var first []string
	for _, want := range known.Want {
		switch {
		case isAuthority(want):
			for _, name := range supported {
				if isCert(name) {
					first = append(first, name)
				}
			}
		case want.Key.Type() == ssh.KeyAlgoRSA:
			first = append(first, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA)
		default:
			first = append(first, want.Key.Type())
		}
	}
	var offer []string
	for _, name := range append(first, slices.DeleteFunc(supported, isCert)...) {
		if !slices.Contains(offer, name) {
			offer = append(offer, name)
		}
	}
	return offer
}

// noKey matches no line of known_hosts: checking it returns the keys known for the server.
type noKey struct{}

func (noKey) Type() string                        { return "none" }
func (noKey) Marshal() []byte                     { return nil }
func (noKey) Verify([]byte, *ssh.Signature) error { return errors.New("not a key") }

// isAuthority reports whether a line trusts a certificate authority instead of a key.
func isAuthority(known knownhosts.KnownKey) bool {
	data, err := os.ReadFile(known.Filename)
	if err != nil {
		return false
	}
	lines := strings.Split(string(data), "\n")
	return known.Line > 0 && known.Line <= len(lines) && strings.HasPrefix(strings.TrimSpace(lines[known.Line-1]), "@cert-authority")
}

// verify is the ssh.HostKeyCallback. A changed key always blocks; an unknown one is saved only if confirmed.
func (k *hostKeys) verify(_ string, _ net.Addr, key ssh.PublicKey) error {
	k.failure = k.judge(key)
	return k.failure
}

func (k *hostKeys) judge(key ssh.PublicKey) error {
	fingerprint := ssh.FingerprintSHA256(key)
	if k.pinned != "" {
		if fingerprint == k.pinned {
			return nil
		}
		return fmt.Errorf("host key %s does not match the pinned %s", fingerprint, k.pinned)
	}
	err := k.check(k.address, &net.TCPAddr{}, key)
	if err == nil {
		return nil
	}
	if revoked, ok := errors.AsType[*knownhosts.RevokedError](err); ok {
		return fmt.Errorf("the host key of %s is revoked in known_hosts: %w", k.address, revoked)
	}
	if known, ok := errors.AsType[*knownhosts.KeyError](err); ok && len(known.Want) > 0 {
		return fmt.Errorf("the host key of %s has changed and the connection was blocked: it now shows %s. Verify it with the server administrator before changing %s", k.address, fingerprint, known.Want[0].Filename)
	}
	if k.confirm == nil {
		return fmt.Errorf("unknown host key %s: add the server to ~/.ssh/known_hosts or paste this fingerprint in Host key", fingerprint)
	}
	name := knownhosts.Normalize(k.address)
	if !k.confirm(fmt.Sprintf("First connection to %s.\n\n%s key fingerprint:\n%s\n\nTrusting it adds the key to known_hosts.", name, key.Type(), fingerprint)) {
		return ErrRefused
	}
	return AppendKnownHost(k.save, knownhosts.Line([]string{k.address}, key))
}

// ErrKnownHostsPath: the file named by the ssh config is not a path of this computer.
var ErrKnownHostsPath = errors.New("check UserKnownHostsFile and which ssh comes first on PATH")

// AppendKnownHost adds one line to a known_hosts file.
func AppendKnownHost(file, line string) error {
	// Also catches /home/me on Windows: written there, ssh would never find the key.
	if !filepath.IsAbs(file) {
		return fmt.Errorf("the key was not saved: %s is not a full path on this computer, %w", file, ErrKnownHostsPath)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	existing, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		line = "\n" + line
	}
	out, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := out.WriteString(line + "\n"); err != nil {
		_ = out.Close() // the write error is the one to report
		return err
	}
	return out.Close()
}
