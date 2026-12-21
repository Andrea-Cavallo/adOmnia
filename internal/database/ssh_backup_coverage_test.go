package database

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// ── ssh_tunnel.go ─────────────────────────────────────────────────────────

func covEd25519Signer(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	return signer, string(pem.EncodeToMemory(block))
}

func covIsolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	return home
}

func TestCovSSHHostPortExpandHomeAndConfig(t *testing.T) {
	cases := []struct {
		host     string
		port     int
		fallback int
		wantHost string
		wantPort int
	}{
		{"db.example.com", 0, 5432, "db.example.com", 5432},
		{"db.example.com:6543", 0, 5432, "db.example.com", 6543},
		{"db.example.com:6543", 9999, 5432, "db.example.com", 9999},
		{"https://db.example.com/", 0, 9200, "db.example.com", 9200},
		{"http://db.example.com:8080/", 0, 80, "db.example.com", 8080},
		{"  [::1]:1234 ", 0, 1, "::1", 1234},
	}
	for _, c := range cases {
		h, p := hostPort(c.host, c.port, c.fallback)
		if h != c.wantHost || p != c.wantPort {
			t.Errorf("hostPort(%q,%d,%d) = %q,%d", c.host, c.port, c.fallback, h, p)
		}
	}
	if got := expandHome("~", "/home/u"); got != filepath.Clean("/home/u") {
		t.Fatalf("expandHome ~ = %q", got)
	}
	if got := expandHome("~/keys/id", "/home/u"); got != filepath.Join("/home/u", "keys/id") {
		t.Fatalf("expandHome ~/ = %q", got)
	}
	if got := expandHome("~\\keys\\id", "/home/u"); got != filepath.Join("/home/u", `keys\id`) {
		t.Fatalf("expandHome ~\\ = %q", got)
	}
	if got := expandHome("/abs/key", "/home/u"); got != "/abs/key" {
		t.Fatalf("expandHome abs = %q", got)
	}
	if got := expandHome("~other/key", "/home/u"); got != "~other/key" {
		t.Fatalf("expandHome other user = %q", got)
	}
	if firstNonEmpty("", "  ", " x ", "y") != "x" || firstNonEmpty("", " ") != "" {
		t.Fatal("firstNonEmpty results wrong")
	}

	cfgPath := filepath.Join(t.TempDir(), "config")
	cfgText := `
# comment
Host staging
  HostName db.internal
  User deploy
  Port 2222
  IdentityFile "~/.ssh/staging_key"

Host *.example.com
  User wildcard
  HostName ignored.example.com

Host !bad.example.com *.example.com
  User negated
`
	if err := os.WriteFile(cfgPath, []byte(cfgText), 0o600); err != nil {
		t.Fatal(err)
	}
	staging := sshConfigFor(cfgPath, "staging")
	if staging["hostname"] != "db.internal" || staging["user"] != "deploy" || staging["port"] != "2222" || staging["identityfile"] != "~/.ssh/staging_key" {
		t.Fatalf("staging config = %v", staging)
	}
	if got := sshConfigFor(cfgPath, "web.example.com"); got["user"] != "wildcard" {
		t.Fatalf("wildcard config = %v", got)
	}
	if got := sshConfigFor(cfgPath, "bad.example.com"); got["user"] != "wildcard" {
		t.Fatalf("negated pattern must not match, fallback wildcard: %v", got)
	}
	if got := sshConfigFor(filepath.Join(t.TempDir(), "absent"), ""); len(got) != 0 {
		t.Fatalf("empty alias = %v", got)
	}
	if got := sshConfigFor(filepath.Join(t.TempDir(), "absent"), "staging"); len(got) != 0 {
		t.Fatalf("missing config = %v", got)
	}
}

func TestCovSSHClientConfigAndKeys(t *testing.T) {
	home := covIsolatedHome(t)
	signer, pemKey := covEd25519Signer(t)
	_ = signer
	keyPath := filepath.Join(home, "id_key")
	if err := os.WriteFile(keyPath, []byte(pemKey), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, addr, err := sshClientConfig(sshTunnelConfig{Host: "db.example.com", User: "u", KeyFile: keyPath})
	if err != nil || addr != "db.example.com:22" || cfg.User != "u" || len(cfg.Auth) != 1 {
		t.Fatalf("sshClientConfig = %+v %q %v", cfg, addr, err)
	}
	if _, _, err := sshClientConfig(sshTunnelConfig{}); err == nil || !strings.Contains(err.Error(), "host is required") {
		t.Fatalf("missing host = %v", err)
	}
	if _, _, err := sshClientConfig(sshTunnelConfig{Host: "db"}); err == nil || !strings.Contains(err.Error(), "user is required") {
		t.Fatalf("missing user = %v", err)
	}
	if _, _, err := sshClientConfig(sshTunnelConfig{Host: "db", User: "u"}); err == nil || !strings.Contains(err.Error(), "set a password or a private key") {
		t.Fatalf("no auth = %v", err)
	}
	if _, _, err := sshClientConfig(sshTunnelConfig{Host: "db", User: "u", Password: "pw", KeyFile: filepath.Join(home, "missing_key")}); err == nil {
		t.Fatal("explicit missing key must fail")
	}
	// Password auth without key works and default port 22.
	cfg, addr, err = sshClientConfig(sshTunnelConfig{Host: "db", Port: 2200, User: "u", Password: "pw"})
	if err != nil || addr != "db:2200" || len(cfg.Auth) != 1 {
		t.Fatalf("password config = %+v %q %v", cfg, addr, err)
	}

	// loadSSHKey: missing, unsupported, encrypted without/with passphrase.
	if _, err := loadSSHKey(filepath.Join(home, "nope"), ""); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing key error = %v", err)
	}
	badKey := filepath.Join(home, "bad")
	if err := os.WriteFile(badKey, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSSHKey(badKey, ""); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("bad key error = %v", err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	encPath := filepath.Join(home, "enc_key")
	if err := os.WriteFile(encPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSSHKey(encPath, ""); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Fatalf("encrypted key error = %v", err)
	}
	if _, err := loadSSHKey(encPath, "wrong"); err == nil {
		t.Fatal("wrong passphrase must fail")
	}
	if _, err := loadSSHKey(encPath, "secret"); err != nil {
		t.Fatalf("right passphrase = %v", err)
	}
}

func TestCovSSHHostKeyCallbackAndOpenTunnelValidation(t *testing.T) {
	home := covIsolatedHome(t)
	signer, _ := covEd25519Signer(t)
	fp := ssh.FingerprintSHA256(signer.PublicKey())
	remote := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}
	cb, err := hostKeyCallback(fp, home)
	if err != nil {
		t.Fatal(err)
	}
	if err := cb("host:22", remote, signer.PublicKey()); err != nil {
		t.Fatalf("pinned fingerprint must match: %v", err)
	}
	cbBad, _ := hostKeyCallback("SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", home)
	if err := cbBad("host:22", remote, signer.PublicKey()); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched pin = %v", err)
	}
	cbUnpinned, _ := hostKeyCallback("", home)
	if err := cbUnpinned("host:22", remote, signer.PublicKey()); err == nil || !strings.Contains(err.Error(), "unknown host key") {
		t.Fatalf("unknown host = %v", err)
	}

	ctx := context.Background()
	if c, tun, err := openTunnel(ctx, dbConnectionRequest{Driver: "sqlite"}); err != nil || tun != nil || c.Driver != "sqlite" {
		t.Fatalf("disabled tunnel = %+v %v %v", c, tun, err)
	}
	bad := []struct {
		name string
		cfg  dbConnectionRequest
		want string
	}{
		{"unknown driver", dbConnectionRequest{Driver: "nope", SSH: sshTunnelConfig{Enabled: true}}, "unsupported"},
		{"sqlite", dbConnectionRequest{Driver: "sqlite", SSH: sshTunnelConfig{Enabled: true}}, "local"},
		{"dsn", dbConnectionRequest{Driver: "postgres", DSN: "postgres://x", SSH: sshTunnelConfig{Enabled: true}}, "connection string"},
		{"srv", dbConnectionRequest{Driver: "mongodb", SRV: true, SSH: sshTunnelConfig{Enabled: true}}, "mongodb+srv"},
		{"multiple hosts", dbConnectionRequest{Driver: "postgres", Host: "a,b", SSH: sshTunnelConfig{Enabled: true}}, "one contact point"},
		{"ssh config", dbConnectionRequest{Driver: "postgres", Host: "db", SSH: sshTunnelConfig{Enabled: true}}, "SSH host is required"},
	}
	for _, c := range bad {
		if _, _, err := openTunnel(ctx, c.cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	// Dial failure is converted to a safe server error.
	refused := dbConnectionRequest{Driver: "postgres", Host: "db", ConnectTimeoutMS: 500,
		SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: 1, User: "u", Password: "p", HostKey: fp}}
	if _, _, err := openTunnel(ctx, refused); err == nil || !strings.Contains(safeDatabaseError(err), "cannot reach") {
		t.Fatalf("refused tunnel = %v", err)
	}
	var nilTunnel *sshTunnel
	nilTunnel.close()

	// serve returns when the listener is closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	(&sshTunnel{ln: ln}).serve("127.0.0.1:1")

	// hostKeyCallback with a known_hosts file accepting the key.
	knownDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(knownDir, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	knownCB, err := hostKeyCallback("", knownDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := knownCB("host:22", remote, signer.PublicKey()); err == nil {
		t.Fatal("empty known_hosts must reject unknown key")
	}
	knownLine := "host " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + "\n"
	if err := os.WriteFile(filepath.Join(knownDir, ".ssh", "known_hosts"), []byte(knownLine), 0o600); err != nil {
		t.Fatal(err)
	}
	knownCB, _ = hostKeyCallback("", knownDir)
	if err := knownCB("host:22", remote, signer.PublicKey()); err != nil {
		t.Fatalf("known_hosts entry must accept key: %v", err)
	}
}

// ── backup.go ─────────────────────────────────────────────────────────────

func TestCovBackupHelpersAndManifests(t *testing.T) {
	if engineName("SQLite3") != "sqlite" || engineName("postgresql") != "postgres" || engineName("mongo") != "mongodb" || engineName("MySQL") != "mysql" {
		t.Fatal("engineName mapping wrong")
	}
	exts := []struct {
		engine, kind string
		gz           bool
		want         string
	}{
		{"sqlite", "native", false, ".db"},
		{"postgres", "native", true, ".dump"},
		{"mysql", "native", true, ".sql.gz"},
		{"mongodb", "native", false, ".archive"},
		{"sqlite", "logical", true, ".sql.gz"},
		{"sqlite", "logical", false, ".sql"},
		{"weird", "native", false, ""},
	}
	for _, e := range exts {
		if got := backupExtension(e.engine, e.kind, e.gz); got != e.want {
			t.Errorf("backupExtension(%s,%s,%v) = %q want %q", e.engine, e.kind, e.gz, got, e.want)
		}
	}
	if env := pgEnv(dbConnectionRequest{Password: "p", SSLMode: "require"}); len(env) != 2 || env[0] != "PGPASSWORD=p" || env[1] != "PGSSLMODE=require" {
		t.Fatalf("pgEnv = %v", env)
	}
	if env := pgEnv(dbConnectionRequest{Password: "p"}); len(env) != 1 {
		t.Fatalf("pgEnv no ssl = %v", env)
	}
	if got := mongoURI(dbConnectionRequest{DSN: " mongodb://x "}); got != " mongodb://x " {
		t.Fatalf("mongoURI dsn = %q", got)
	}
	if got := mongoURI(dbConnectionRequest{Host: "h", Port: 27017, Database: "d"}); got != "mongodb://h:27017/d" {
		t.Fatalf("mongoURI = %q", got)
	}
	if got := mongoURI(dbConnectionRequest{User: "u", Password: "p", Host: "h", Port: 1, Database: "d"}); got != "mongodb://u:p@h:1/d" {
		t.Fatalf("mongoURI auth = %q", got)
	}

	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.txt")
	if err := writeCompressed(plain, false, func(w io.Writer) error { _, err := io.WriteString(w, "hello"); return err }); err != nil {
		t.Fatal(err)
	}
	gzFile := filepath.Join(dir, "gz.txt.gz")
	if err := writeCompressed(gzFile, true, func(w io.Writer) error { _, err := io.WriteString(w, "hello gz"); return err }); err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(mustRead(t, gzFile)))
	if err != nil {
		t.Fatal(err)
	}
	unzipped, _ := io.ReadAll(zr)
	_ = zr.Close()
	if string(unzipped) != "hello gz" {
		t.Fatalf("gzip content = %q", unzipped)
	}
	failPath := filepath.Join(dir, "fail.bin")
	if err := writeCompressed(failPath, true, func(w io.Writer) error { return errors.New("nope") }); err == nil {
		t.Fatal("writeCompressed must propagate fill error")
	}
	if _, err := os.Stat(failPath + ".partial"); !os.IsNotExist(err) {
		t.Fatal("failed writeCompressed left partial file")
	}
	if err := copyFileTo(filepath.Join(dir, "missing"), io.Discard); err == nil {
		t.Fatal("copyFileTo missing must fail")
	}
	size, sum, err := fileDigest(plain)
	if err != nil || size != 5 || len(sum) != 64 {
		t.Fatalf("fileDigest = %d %q %v", size, sum, err)
	}
	if _, _, err := fileDigest(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("fileDigest missing must fail")
	}
	man := backupManifest{Format: "adomnia-db-backup", File: "x.db", Engine: "sqlite", Kind: "native", Size: size, SHA256: sum}
	if err := writeManifest(plain, man); err != nil {
		t.Fatal(err)
	}
	gotMan, err := readManifest(plain)
	if err != nil || gotMan.SHA256 != sum || gotMan.Engine != "sqlite" {
		t.Fatalf("readManifest = %+v %v", gotMan, err)
	}
	if _, err := readManifest(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("readManifest missing must fail")
	}
	tail, err := readTail(gzFile, true, 4)
	if err != nil || tail != "o gz" {
		t.Fatalf("readTail gz = %q %v", tail, err)
	}
	if _, err := readTail(filepath.Join(dir, "missing"), false, 4); err == nil {
		t.Fatal("readTail missing must fail")
	}
	badGz := filepath.Join(dir, "bad.gz")
	if err := os.WriteFile(badGz, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readTail(badGz, true, 4); err == nil {
		t.Fatal("readTail bad gzip must fail")
	}

	covBackupHelpersAndManifestsPart2(t, dir)
}

// covBackupHelpersAndManifestsPart2 continues TestCovBackupHelpersAndManifests with the same fixtures.
func covBackupHelpersAndManifestsPart2(t *testing.T, dir string) {
	t.Helper()

	// applyRetention removes oldest backups beyond keep, and stray manifests are cleaned.
	retDir := t.TempDir()
	for _, name := range []string{"p-20260101-000000.db", "p-20260102-000000.db", "p-20260103-000000.db"} {
		if err := os.WriteFile(filepath.Join(retDir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeManifest(filepath.Join(retDir, name), backupManifest{File: name}); err != nil {
			t.Fatal(err)
		}
	}
	if removed := applyRetention(retDir, "p", 0); len(removed) != 0 {
		t.Fatalf("retention 0 removed %v", removed)
	}
	removed := applyRetention(retDir, "p", 2)
	if len(removed) != 1 || removed[0] != "p-20260101-000000.db" {
		t.Fatalf("retention removed %v", removed)
	}
	if matches, _ := filepath.Glob(filepath.Join(retDir, "p-*.db")); len(matches) != 2 {
		t.Fatalf("retention kept %v", matches)
	}

	// verifyBackup branches.
	writeVerified := func(name string, gz bool, content string, man backupManifest) (string, backupManifest) {
		p := filepath.Join(dir, name)
		if err := writeCompressed(p, gz, func(w io.Writer) error { _, err := io.WriteString(w, content); return err }); err != nil {
			t.Fatal(err)
		}
		man.Compressed = gz
		var err error
		man.Size, man.SHA256, err = fileDigest(p)
		if err != nil {
			t.Fatal(err)
		}
		return p, man
	}
	ctx := context.Background()
	p, m := writeVerified("logical.gz", true, "select 1;\n-- adOmnia backup completed\n", backupManifest{Kind: "logical"})
	if verified, err := verifyBackup(ctx, p, m); err != nil || !strings.Contains(verified, "gzip stream") || !strings.Contains(verified, "complete script") {
		t.Fatalf("logical gz verify = %q %v", verified, err)
	}
	p, m = writeVerified("truncated.sql", false, "CREATE TABLE t (a INT);", backupManifest{Kind: "logical"})
	if _, err := verifyBackup(ctx, p, m); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("truncated logical = %v", err)
	}
	p, m = writeVerified("mysqldump.sql", false, "-- Dump completed\n", backupManifest{Kind: "native", Engine: "mysql"})
	if verified, err := verifyBackup(ctx, p, m); err != nil || !strings.Contains(verified, "complete dump") {
		t.Fatalf("mysql verify = %q %v", verified, err)
	}
	p, m = writeVerified("mysql-bad.sql", false, "-- incomplete\n", backupManifest{Kind: "native", Engine: "mysql"})
	if _, err := verifyBackup(ctx, p, m); err == nil || !strings.Contains(err.Error(), "mysqldump") {
		t.Fatalf("mysql truncated = %v", err)
	}
	p, m = writeVerified("corrupt.db", false, "not a sqlite database at all", backupManifest{Kind: "native", Engine: "sqlite"})
	if _, err := verifyBackup(ctx, p, m); err == nil {
		t.Fatal("corrupt sqlite backup must fail integrity_check")
	}
	// Damaged compressed stream with matching checksum.
	badStream := filepath.Join(dir, "damaged.gz")
	if err := os.WriteFile(badStream, []byte("not gzip data"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, h, _ := fileDigest(badStream)
	if _, err := verifyBackup(ctx, badStream, backupManifest{Kind: "logical", Compressed: true, Size: s, SHA256: h}); err == nil || !strings.Contains(err.Error(), "compressed stream is damaged") {
		t.Fatalf("damaged gzip = %v", err)
	}
	if _, err := verifyBackup(ctx, filepath.Join(dir, "missing"), backupManifest{}); err == nil {
		t.Fatal("missing backup verify must fail")
	}

	// serverVersion and estimateSize.
	if got := serverVersion(ctx, dbQueryRequest{Connection: editFixture(t)}, "sqlite"); got == "" {
		t.Fatal("sqlite version must be reported")
	}
	if got := serverVersion(ctx, dbQueryRequest{}, "unknown"); got != "" {
		t.Fatalf("unknown version = %q", got)
	}
	cfg := editFixture(t)
	if got := estimateSize(ctx, dbQueryRequest{Connection: cfg}, cfg, "sqlite"); got <= 0 {
		t.Fatalf("sqlite size = %d", got)
	}
	if got := estimateSize(ctx, dbQueryRequest{}, dbConnectionRequest{}, "unknown"); got != 0 {
		t.Fatalf("unknown size = %d", got)
	}
	if err := checkFreeSpace(ctx, dir, dbQueryRequest{}, dbConnectionRequest{}, "unknown"); err != nil {
		t.Fatalf("checkFreeSpace = %v", err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCovBackupRunErrors(t *testing.T) {
	cfg := editFixture(t)
	ctx := context.Background()
	if _, err := runBackup(ctx, dbQueryRequest{Connection: cfg}, "x", backupOptions{Folder: "relative"}); err == nil {
		t.Fatal("relative folder must fail")
	}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "sqlserver", Host: "h"}}, "x", backupOptions{Folder: t.TempDir(), Kind: "native"}); err == nil || !strings.Contains(err.Error(), "native backups run on the server") {
		t.Fatalf("sqlserver native = %v", err)
	}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "oracle", Host: "h"}}, "x", backupOptions{Folder: t.TempDir(), Kind: "native"}); err == nil || !strings.Contains(err.Error(), "native backups run on the server") {
		t.Fatalf("oracle native = %v", err)
	}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: dbConnectionRequest{Driver: "mongodb", Host: "h"}}, "x", backupOptions{Folder: t.TempDir(), Kind: "logical"}); err == nil || !strings.Contains(err.Error(), "logical backups are SQL scripts") {
		t.Fatalf("mongodb logical = %v", err)
	}
	if _, err := runBackup(ctx, dbQueryRequest{ConnectionID: "missing"}, "x", backupOptions{Folder: t.TempDir()}); err == nil {
		t.Fatal("missing saved connection must fail")
	}
	// Existing backup with the same second-precision name is refused.
	dir := t.TempDir()
	now := time.Now()
	for _, ts := range []time.Time{now, now.Add(time.Second)} {
		p := filepath.Join(dir, "dup-"+ts.Format("20060102-150405")+".db")
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runBackup(ctx, dbQueryRequest{Connection: cfg}, "dup", backupOptions{Folder: dir, Kind: "native"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate backup = %v", err)
	}
	// Nested logical backup for non-SQL engine covered above; writeBackupFile unknown engine.
	var man backupManifest
	if err := writeBackupFile(ctx, cfg, dbQueryRequest{}, "cassandra", filepath.Join(dir, "x"), &man); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("writeBackupFile unknown = %v", err)
	}
	// runTool missing tool.
	if err := runTool(ctx, filepath.Join(dir, "out"), false, "definitely-not-a-db-tool", nil); err == nil || !strings.Contains(err.Error(), "was not found on PATH") {
		t.Fatalf("runTool missing = %v", err)
	}
	// Logical backup of a database with no tables still succeeds and includes the trailer.
	empty := sqliteWith(t, "empty.db")
	res, err := runBackup(ctx, dbQueryRequest{Connection: empty}, "empty", backupOptions{Folder: t.TempDir(), Kind: "logical", Compress: true})
	if err != nil || res.Path == "" || !strings.Contains(res.Verified, "gzip stream") {
		t.Fatalf("empty logical backup = %+v %v", res, err)
	}
}

// ── backup_jobs.go ────────────────────────────────────────────────────────

func TestCovBackupScheduleHelpersAndHistory(t *testing.T) {
	base := time.Date(2026, 3, 30, 10, 15, 0, 0, time.Local)
	if got := nextRun(backupSchedule{Every: "hourly", At: "bad"}, base); got.Minute() != 0 {
		t.Fatalf("hourly invalid At = %v", got)
	}
	if got := nextRun(backupSchedule{Every: "daily", At: "bad"}, base); !got.After(base) || got.Hour() != 0 || got.Minute() != 0 {
		t.Fatalf("daily invalid At = %v", got)
	}
	if got := nextRun(backupSchedule{Every: "yearly", At: "12:00"}, base); !got.Equal(time.Date(2026, 3, 30, 12, 0, 0, 0, time.Local)) {
		t.Fatalf("unknown frequency = %v", got)
	}
	// dueRuns: not yet due and exactly due.
	if due, missed := dueRuns(backupSchedule{Every: "daily", At: "02:00", Created: base}, base); due || missed != 0 {
		t.Fatalf("not due = %v %d", due, missed)
	}
	if due, missed := dueRuns(backupSchedule{Every: "daily", At: "10:15", LastRun: base.Add(-24 * time.Hour)}, base); !due || missed != 0 {
		t.Fatalf("due = %v %d", due, missed)
	}
	if err := validateSchedule(backupSchedule{ConnectionID: "c", Every: "weekly", At: "02:00", Folder: t.TempDir()}); err != nil {
		t.Fatalf("valid schedule = %v", err)
	}
	if majorOf(" 17.4.1 ") != 17 || majorOf("") != 0 || majorOf("nope") != 0 {
		t.Fatal("majorOf results wrong")
	}

	openSavedConnections(t)
	if got := readHistory(10); len(got) != 0 {
		t.Fatalf("empty history = %v", got)
	}
	appendHistory(historyEntry{Kind: "backup", Connection: "c", Outcome: "ok"})
	appendHistory(historyEntry{Kind: "restore", Connection: "c", Outcome: "error", Error: "boom"})
	hist := readHistory(10)
	if len(hist) != 2 || hist[0].Kind != "restore" || hist[1].Kind != "backup" {
		t.Fatalf("history = %+v", hist)
	}
	if err := saveSchedules([]backupSchedule{{ID: "s1"}}); err != nil {
		t.Fatal(err)
	}
	updateSchedule("missing", func(*backupSchedule) { t.Fatal("callback must not run") })
	updateSchedule("s1", func(s *backupSchedule) { s.LastOutcome = "ok" })
	if got := loadSchedules(); len(got) != 1 || got[0].LastOutcome != "ok" {
		t.Fatalf("updated schedules = %+v", got)
	}
	// Schedules without action just list, with nil file normalized to [].
	w := serveDatabase(t, http.MethodPost, "/database/backup/schedules", map[string]any{"action": "unknown"})
	if w.Code != http.StatusOK || !strings.HasPrefix(strings.TrimSpace(w.Body.String()), "[") {
		t.Fatalf("list schedules = %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/backup/schedules", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad schedules JSON = %d", w.Code)
	}
}

func TestCovRestoreTargetAndFileBranches(t *testing.T) {
	cfg := editFixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	if _, _, _, err := restoreTarget(ctx, restoreRequest{File: "relative.sql"}); err == nil {
		t.Fatal("relative restore file must fail")
	}
	if _, _, _, err := restoreTarget(ctx, restoreRequest{File: filepath.Join(dir, "missing.sql")}); err == nil {
		t.Fatal("missing restore file must fail")
	}
	// Unmanifested .sql script is accepted as logical with a warning.
	sqlFile := filepath.Join(dir, "plain.sql")
	if err := os.WriteFile(sqlFile, []byte("CREATE TABLE t (a INT);"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, _, closeTunnel, err := restoreTarget(ctx, restoreRequest{Connection: cfg, File: sqlFile})
	if err != nil || !p.Compatible || p.Manifest.Kind != "logical" || len(p.Warnings) == 0 || !strings.Contains(p.Overwrites, "script runs") {
		t.Fatalf("plain sql preview = %+v %v", p, err)
	}
	closeTunnel()
	// Non-SQL file without manifest is refused.
	binFile := filepath.Join(dir, "dump.bin")
	if err := os.WriteFile(binFile, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := restoreTarget(ctx, restoreRequest{Connection: cfg, File: binFile}); err == nil || !strings.Contains(err.Error(), "no adOmnia manifest") {
		t.Fatalf("unmanifested non-sql = %v", err)
	}
	// Incompatible engine manifest warns.
	incFile := filepath.Join(dir, "inc.dump")
	if err := os.WriteFile(incFile, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(incFile, backupManifest{Engine: "postgres", Kind: "native"}); err != nil {
		t.Fatal(err)
	}
	p, _, closeTunnel, err = restoreTarget(ctx, restoreRequest{Connection: cfg, File: incFile})
	if err != nil || p.Compatible || len(p.Warnings) == 0 || !strings.Contains(p.Warnings[0], "postgres") {
		t.Fatalf("incompatible preview = %+v %v", p, err)
	}
	closeTunnel()
	// Newer server version warns on compatible manifest.
	newerFile := filepath.Join(dir, "newer.db")
	if err := os.WriteFile(newerFile, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(newerFile, backupManifest{Engine: "sqlite", Kind: "native", ServerVersion: "999.0"}); err != nil {
		t.Fatal(err)
	}
	p, _, closeTunnel, err = restoreTarget(ctx, restoreRequest{Connection: cfg, File: newerFile})
	if err != nil || !p.Compatible || len(p.Warnings) == 0 || !strings.Contains(p.Warnings[0], "newer server") {
		t.Fatalf("newer preview = %+v %v", p, err)
	}
	closeTunnel()
	// SQLite target overwrites message mentions replacing the file.
	if !strings.Contains(p.Overwrites, "file is replaced") {
		t.Fatalf("sqlite overwrites = %q", p.Overwrites)
	}
	// Restore with missing saved connection.
	if _, _, closeTunnel, err := restoreTarget(ctx, restoreRequest{ConnectionID: "missing", File: sqlFile}); err == nil {
		t.Fatal("missing saved connection must fail")
	} else if closeTunnel != nil {
		closeTunnel()
	}

	// openBackupStream branches.
	if _, err := openBackupStream(filepath.Join(dir, "missing"), false); err == nil {
		t.Fatal("missing backup stream must fail")
	}
	f, err := openBackupStream(sqlFile, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	badGz := filepath.Join(dir, "bad.gz")
	if err := os.WriteFile(badGz, []byte("not gz"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openBackupStream(badGz, true); err == nil {
		t.Fatal("bad gzip stream must fail")
	}

	// restoreFile errors.
	if err := restoreFile(ctx, restoreRequest{File: filepath.Join(dir, "missing.sql")}, cfg, backupManifest{Kind: "logical"}); err == nil {
		t.Fatal("missing logical restore file must fail")
	}
	if err := restoreFile(ctx, restoreRequest{File: binFile}, cfg, backupManifest{Kind: "native", Engine: "cassandra"}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("unsupported native restore = %v", err)
	}
	if err := restoreTool(ctx, "definitely-not-a-restore-tool", nil, nil); err == nil || !strings.Contains(err.Error(), "was not found on PATH") {
		t.Fatalf("restoreTool missing = %v", err)
	}
	// Logical restore executes the script against SQLite.
	logFile := filepath.Join(dir, "restore.sql")
	if err := os.WriteFile(logFile, []byte("INSERT INTO logs VALUES ('restored');"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := restoreFile(ctx, restoreRequest{Connection: cfg, File: logFile}, cfg, backupManifest{Kind: "logical"}); err != nil {
		t.Fatalf("logical restore = %v", err)
	}

	covRestoreTargetAndFileBranchesPart2(t, dir, ctx, cfg, sqlFile)
}

// covRestoreTargetAndFileBranchesPart2 continues TestCovRestoreTargetAndFileBranches with the same fixtures.
func covRestoreTargetAndFileBranchesPart2(t *testing.T, dir string, ctx context.Context, cfg dbConnectionRequest, sqlFile string) {
	t.Helper()
	failingLog := filepath.Join(dir, "failing.sql")
	if err := os.WriteFile(failingLog, []byte("INSERT INTO missing VALUES (1);"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := restoreFile(ctx, restoreRequest{Connection: cfg, File: failingLog}, cfg, backupManifest{Kind: "logical"}); err == nil || !strings.Contains(err.Error(), "statements failed") {
		t.Fatalf("failing logical restore = %v", err)
	}

	// restoreSQLite validation errors.
	if err := restoreSQLite(ctx, restoreRequest{File: sqlFile}, dbConnectionRequest{SQLitePath: "relative.db"}, backupManifest{Kind: "native", Engine: "sqlite"}); err == nil {
		t.Fatal("relative sqlite restore target must fail")
	}
	if err := restoreSQLite(ctx, restoreRequest{File: filepath.Join(dir, "missing.db")}, cfg, backupManifest{Kind: "native", Engine: "sqlite"}); err == nil {
		t.Fatal("missing sqlite backup must fail")
	}
}

func TestCovBackupJobsHandlersErrors(t *testing.T) {
	openSavedConnections(t)
	cfg := editFixture(t)
	dir := t.TempDir()

	w := serveDatabase(t, http.MethodPost, "/database/backup/run", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("backup run bad json = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/restore/preview", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("restore preview bad json = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/restore/preview", map[string]any{"connection": cfg, "file": filepath.Join(dir, "missing.sql")})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("restore preview missing = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/restore", "{")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("restore bad json = %d", w.Code)
	}
	ro := cfg
	ro.ReadOnly = true
	w = serveDatabase(t, http.MethodPost, "/database/restore", map[string]any{"connection": ro, "file": filepath.Join(dir, "missing.sql"), "confirm": true})
	if w.Code != http.StatusForbidden {
		t.Fatalf("restore read-only = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/restore", map[string]any{"connection": cfg, "file": filepath.Join(dir, "missing.sql")})
	if w.Code != http.StatusConflict {
		t.Fatalf("restore unconfirmed = %d", w.Code)
	}
	w = serveDatabase(t, http.MethodPost, "/database/restore", map[string]any{"connection": cfg, "file": filepath.Join(dir, "missing.sql"), "confirm": true})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("restore missing file = %d %s", w.Code, w.Body.String())
	}
	// Incompatible backup fails after confirm.
	incFile := filepath.Join(dir, "inc.dump")
	if err := os.WriteFile(incFile, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(incFile, backupManifest{Engine: "postgres", Kind: "native"}); err != nil {
		t.Fatal(err)
	}
	w = serveDatabase(t, http.MethodPost, "/database/restore", map[string]any{"connection": cfg, "file": incFile, "confirm": true})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "postgres") {
		t.Fatalf("incompatible restore = %d %s", w.Code, w.Body.String())
	}
	// History recorded the failed restores.
	if hist := readHistory(50); len(hist) == 0 {
		t.Fatal("failed restores must be recorded in history")
	}
	// Schedule save with nil file still returns [].
	w = serveDatabase(t, http.MethodPost, "/database/backup/history", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("history handler = %d", w.Code)
	}
	// Open backup stream on a valid gzipped logical file.
	logGz := filepath.Join(dir, "log.sql.gz")
	if err := writeCompressed(logGz, true, func(w io.Writer) error { _, err := io.WriteString(w, "SELECT 1;"); return err }); err != nil {
		t.Fatal(err)
	}
	stream, err := openBackupStream(logGz, true)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(stream)
	_ = stream.Close()
	if string(data) != "SELECT 1;" {
		t.Fatalf("gz stream = %q", data)
	}
}
