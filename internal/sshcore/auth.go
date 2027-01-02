package sshcore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const attempts = 3

type asking func(Question) (string, bool)

// authMethods follows OpenSSH: keys (files, then agent), then questions, then password. A password given in
// advance goes first, or the keys could use up the attempts of the server. The returned function closes the agent.
func authMethods(t Target, e Effective, label string, ask asking) ([]ssh.AuthMethod, func(), error) {
	signers, closeAgent, err := keySigners(t, e, ask)
	if err != nil {
		return nil, nil, err
	}
	var methods []ssh.AuthMethod
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}
	if t.Password != "" || ask != nil {
		p := &passwords{saved: t.Password, label: label, ask: ask, seen: map[string]bool{}}
		tries := attempts
		if ask == nil {
			tries = 1 // the saved password was wrong: there is nobody to ask again
		}
		typed := []ssh.AuthMethod{
			ssh.RetryableAuthMethod(ssh.KeyboardInteractive(p.challenge), tries),
			ssh.RetryableAuthMethod(ssh.PasswordCallback(p.password), tries),
		}
		if t.Password != "" {
			methods = append(typed, methods...)
		} else {
			methods = append(methods, typed...)
		}
	}
	if len(methods) == 0 {
		closeAgent()
		return nil, nil, errors.New("set a password or a private key")
	}
	return methods, closeAgent, nil
}

// passwords answers what the server asks: first with the saved password, then with the user.
type passwords struct {
	saved string
	label string
	ask   asking
	seen  map[string]bool // questions already asked: asked again, the answer was wrong
}

func (p *passwords) answer(question string) (string, error) {
	if p.ask == nil {
		return "", errors.New("the server asks for something that is not saved")
	}
	answer, ok := p.ask(Question{Text: question, Retry: p.seen[question]})
	if !ok {
		return "", ErrRefused
	}
	p.seen[question] = true
	return answer, nil
}

func (p *passwords) password() (string, error) {
	if saved := p.saved; saved != "" {
		p.saved = ""
		return saved, nil
	}
	return p.answer("Password for " + p.label)
}

func (p *passwords) challenge(name, instruction string, questions []string, echo []bool) ([]string, error) {
	answers := make([]string, len(questions))
	for i, question := range questions {
		if p.saved != "" && !echo[i] && strings.Contains(strings.ToLower(question), "password") {
			answers[i], _ = p.password() // the saved one: no question, no error
			continue
		}
		text := strings.TrimSpace(strings.Join([]string{name, instruction, question}, "\n"))
		answer, err := p.answer(text)
		if err != nil {
			return nil, err
		}
		answers[i] = answer
	}
	return answers, nil
}

// keySigners lists the keys to offer. An encrypted key held by the agent needs no passphrase.
func keySigners(t Target, e Effective, ask asking) ([]ssh.Signer, func(), error) {
	files, only := e.IdentityFiles, e.identitiesOnly
	if t.IdentityFile != "" {
		files, only = []string{ExpandHome(t.IdentityFile)}, true
	}
	held, closeAgent := agentSigners(e.identityAgent)
	var signers []ssh.Signer
	var unusable error
	for _, file := range files {
		signer, err := loadKey(file, t.Passphrase, held, ask)
		if err != nil {
			if t.IdentityFile != "" {
				closeAgent()
				return nil, nil, err
			}
			if unusable == nil && !errors.Is(err, os.ErrNotExist) {
				unusable = err
			}
			continue // the files of the configuration are optional, as for ssh
		}
		if cert := certificate(file, signer); cert != nil {
			signers = append(signers, cert)
		}
		signers = append(signers, signer)
	}
	if !only {
		for _, signer := range held {
			if find(signers, signer.PublicKey()) == nil {
				signers = append(signers, signer)
			}
		}
	}
	if len(signers) == 0 && unusable != nil && t.Password == "" && ask == nil {
		closeAgent()
		return nil, nil, unusable // nothing else to sign in with: say why
	}
	return signers, closeAgent, nil
}

func find(signers []ssh.Signer, key ssh.PublicKey) ssh.Signer {
	for _, signer := range signers {
		if bytes.Equal(signer.PublicKey().Marshal(), key.Marshal()) {
			return signer
		}
	}
	return nil
}

// loadKey reads a private key. The passphrase is asked only if the server accepts the key.
func loadKey(file, passphrase string, held []ssh.Signer, ask asking) (ssh.Signer, error) {
	if public := publicKey(file); public != nil {
		if signer := find(held, public); signer != nil {
			return signer, nil
		}
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("private key %s not found: %w", file, os.ErrNotExist)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read private key %s", file)
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return signer, nil
	}
	missing, encrypted := errors.AsType[*ssh.PassphraseMissingError](err)
	if !encrypted {
		return nil, fmt.Errorf("unsupported private key %s", file)
	}
	if passphrase != "" {
		if signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase)); err != nil {
			return nil, errors.New("wrong passphrase or unsupported private key")
		}
		return signer, nil
	}
	if ask == nil {
		return nil, errors.New("the private key is encrypted, enter its passphrase")
	}
	public := missing.PublicKey
	if public == nil {
		public = publicKey(file)
	}
	if public == nil {
		return nil, fmt.Errorf("the encrypted key %s needs its .pub file next to it", file)
	}
	if signer := find(held, public); signer != nil {
		return signer, nil
	}
	return &lockedKey{file: file, data: data, public: public, ask: ask}, nil
}

func publicKey(file string) ssh.PublicKey {
	data, err := os.ReadFile(file + ".pub")
	if err != nil {
		return nil
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey(data)
	if err != nil {
		return nil
	}
	return key
}

// certificate returns the signer of <file>-cert.pub, or nil.
func certificate(file string, signer ssh.Signer) ssh.Signer {
	data, err := os.ReadFile(file + "-cert.pub")
	if err != nil {
		return nil
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey(data)
	if err != nil {
		return nil
	}
	cert, ok := key.(*ssh.Certificate)
	if !ok {
		return nil
	}
	signed, err := ssh.NewCertSigner(cert, signer)
	if err != nil {
		return nil
	}
	return signed
}

// lockedKey is an encrypted key that asks its passphrase when it has to sign.
type lockedKey struct {
	file   string
	data   []byte
	public ssh.PublicKey
	ask    asking
	signer ssh.Signer
}

func (k *lockedKey) PublicKey() ssh.PublicKey { return k.public }

func (k *lockedKey) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	return k.SignWithAlgorithm(rand, data, "")
}

func (k *lockedKey) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	for try := 0; k.signer == nil; try++ {
		if try == attempts {
			return nil, errors.New("wrong passphrase")
		}
		answer, ok := k.ask(Question{Text: "Passphrase for " + k.file, Retry: try > 0})
		if !ok {
			return nil, ErrRefused
		}
		if signer, err := ssh.ParsePrivateKeyWithPassphrase(k.data, []byte(answer)); err == nil {
			k.signer = signer
		}
	}
	if signer, ok := k.signer.(ssh.AlgorithmSigner); ok && algorithm != "" {
		return signer.SignWithAlgorithm(rand, data, algorithm)
	}
	return k.signer.Sign(rand, data)
}

// agentSigners lists the keys of the ssh agent. No agent means no keys: it is optional.
func agentSigners(address string) ([]ssh.Signer, func()) {
	none := func() {}
	if address == "none" {
		return nil, none
	}
	if address == "" || address == "SSH_AUTH_SOCK" {
		address = os.Getenv("SSH_AUTH_SOCK")
	}
	conn, err := dialAgent(ExpandHome(address))
	if err != nil {
		return nil, none
	}
	signers, err := agent.NewClient(conn).Signers()
	if err != nil {
		_ = conn.Close()
		return nil, none
	}
	return signers, func() { _ = conn.Close() }
}
