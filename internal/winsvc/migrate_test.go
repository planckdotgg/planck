package winsvc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func noLock(t *testing.T) {
	old := lockConfigDir
	lockConfigDir = func(string) error { return nil }
	t.Cleanup(func() { lockConfigDir = old })
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestMigrateConfig: every host file is copied into a new service
// directory, host.json's identity paths move with them, and the user's
// directory is left as it was.
func TestMigrateConfig(t *testing.T) {
	noLock(t)
	from := filepath.Join(t.TempDir(), "user", "planck")
	to := filepath.Join(t.TempDir(), "ProgramData", "Planck", "host")
	hostJSON, _ := json.Marshal(map[string]any{
		"hostID": "abc", "name": "bigboi", "controlPort": 47801,
		"certPath": filepath.Join(from, "host-cert.pem"), "keyPath": filepath.Join(from, "host-key.pem"),
	})
	writeFiles(t, from, map[string]string{
		"host.json": string(hostJSON), "host-cert.pem": "CERT", "host-key.pem": "KEY",
		"paired-clients.json": `{"clients":[]}`, "client.json": "{}",
	})
	m, err := MigrateConfig(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Copied, HostFiles) || len(m.Kept)+len(m.Missing) != 0 {
		t.Fatalf("migration %+v", m)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(to, "host.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["certPath"] != filepath.Join(to, "host-cert.pem") || cfg["keyPath"] != filepath.Join(to, "host-key.pem") {
		t.Errorf("identity paths %v, %v, want them in %s", cfg["certPath"], cfg["keyPath"], to)
	}
	if cfg["hostID"] != "abc" || cfg["name"] != "bigboi" || cfg["controlPort"] != float64(47801) {
		t.Errorf("host.json fields changed: %v", cfg)
	}
	if read(t, filepath.Join(to, "host-key.pem")) != "KEY" {
		t.Error("key not copied")
	}
	if _, err := os.Stat(filepath.Join(to, "client.json")); !os.IsNotExist(err) {
		t.Error("a client file was copied")
	}
	if read(t, filepath.Join(from, "host.json")) != string(hostJSON) {
		t.Error("the user's host.json changed")
	}
}

// TestMigrateConfigNeverOverwrites: a second migration, or one into a
// directory the service already wrote, keeps what is there.
func TestMigrateConfigNeverOverwrites(t *testing.T) {
	noLock(t)
	from, to := t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{"host-key.pem": "OLD KEY", "paired-clients.json": "OLD"})
	writeFiles(t, to, map[string]string{"host-key.pem": "SERVICE KEY"})
	m, err := MigrateConfig(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Kept, []string{"host-key.pem"}) || !slices.Equal(m.Copied, []string{"paired-clients.json"}) ||
		!slices.Equal(m.Missing, []string{"host.json", "host-cert.pem"}) {
		t.Fatalf("migration %+v", m)
	}
	if read(t, filepath.Join(to, "host-key.pem")) != "SERVICE KEY" {
		t.Error("an existing key was overwritten")
	}
	again, err := MigrateConfig(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Copied) != 0 || len(again.Kept) != 2 {
		t.Errorf("second migration %+v", again)
	}
}

// TestMigrateConfigNoSource: a machine that never hosted as the user has
// nothing to carry; the service directory is still made.
func TestMigrateConfigNoSource(t *testing.T) {
	noLock(t)
	to := filepath.Join(t.TempDir(), "host")
	m, err := MigrateConfig(filepath.Join(t.TempDir(), "absent"), to)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Missing, HostFiles) || len(m.Copied) != 0 {
		t.Fatalf("migration %+v", m)
	}
	if fi, err := os.Stat(to); err != nil || !fi.IsDir() {
		t.Fatalf("service directory: %v", err)
	}
}

// TestMovePathsKeepsOtherLocations: identity files kept elsewhere stay
// where host.json says.
func TestMovePathsKeepsOtherLocations(t *testing.T) {
	root := filepath.Dir(t.TempDir())
	from, to := filepath.Join(root, "home", "planck"), filepath.Join(root, "srv", "planck")
	cert, key := filepath.Join(root, "elsewhere", "cert.pem"), filepath.Join(root, "home", "planck-old", "key.pem")
	in, _ := json.Marshal(map[string]string{"certPath": cert, "keyPath": key})
	out, names, outside, err := movePaths(in, from, to)
	if err != nil || string(out) != string(in) || names != [2]string{} || !slices.Equal(outside, []string{cert, key}) {
		t.Fatalf("%s, %q, %q, %v", out, names, outside, err)
	}
	if _, _, _, err := movePaths([]byte("not json"), from, to); err == nil {
		t.Error("a broken host.json migrated")
	}
	if _, _, _, err := movePaths([]byte(`{"certPath":"identity/cert.pem"}`), from, to); err == nil {
		t.Error("a relative certPath migrated")
	}
}

// TestMigrateConfigCustomIdentityNames: a host.json that names its own
// certificate and key files gets those files copied, and its paths point
// at the copies.
func TestMigrateConfigCustomIdentityNames(t *testing.T) {
	noLock(t)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "host")
	hostJSON, _ := json.Marshal(map[string]any{
		"hostID": "abc", "certPath": filepath.Join(from, "custom-cert.pem"), "keyPath": filepath.Join(from, "custom-key.pem"),
	})
	writeFiles(t, from, map[string]string{"host.json": string(hostJSON), "custom-cert.pem": "CERT", "custom-key.pem": "KEY"})
	m, err := MigrateConfig(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"host.json", "custom-cert.pem", "custom-key.pem"}; !slices.Equal(m.Copied, want) ||
		!slices.Equal(m.Missing, []string{"paired-clients.json"}) {
		t.Fatalf("migration %+v", m)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(to, "host.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["certPath"] != filepath.Join(to, "custom-cert.pem") || cfg["keyPath"] != filepath.Join(to, "custom-key.pem") {
		t.Errorf("identity paths %v, %v", cfg["certPath"], cfg["keyPath"])
	}
	if read(t, filepath.Join(to, "custom-cert.pem")) != "CERT" || read(t, filepath.Join(to, "custom-key.pem")) != "KEY" {
		t.Error("identity files not copied")
	}
	for _, n := range []string{"host-cert.pem", "host-key.pem"} {
		if _, err := os.Stat(filepath.Join(to, n)); !os.IsNotExist(err) {
			t.Errorf("%s appeared: %v", n, err)
		}
	}
}

// TestMigrateConfigMissingIdentityFile: when host.json names a key that is
// not there, migration fails and writes nothing, not even the directory.
func TestMigrateConfigMissingIdentityFile(t *testing.T) {
	noLock(t)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "host")
	hostJSON, _ := json.Marshal(map[string]any{
		"certPath": filepath.Join(from, "custom-cert.pem"), "keyPath": filepath.Join(from, "custom-key.pem"),
	})
	writeFiles(t, from, map[string]string{"host.json": string(hostJSON), "custom-cert.pem": "CERT", "paired-clients.json": "{}"})
	if _, err := MigrateConfig(from, to); err == nil || !strings.Contains(err.Error(), "custom-key.pem") {
		t.Fatalf("err = %v, want one naming custom-key.pem", err)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("destination touched: %v", err)
	}
}

// TestMigrateConfigNestedIdentity: identity files in a directory below the
// user's config directory are copied to the same place below the service
// directory, and host.json points there.
func TestMigrateConfigNestedIdentity(t *testing.T) {
	noLock(t)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "host")
	id := filepath.Join(from, "identity")
	hostJSON, _ := json.Marshal(map[string]any{
		"hostID": "abc", "certPath": filepath.Join(id, "cert.pem"), "keyPath": filepath.Join(id, "key.pem"),
	})
	writeFiles(t, from, map[string]string{"host.json": string(hostJSON)})
	writeFiles(t, id, map[string]string{"cert.pem": "CERT", "key.pem": "KEY"})
	m, err := MigrateConfig(from, to)
	if err != nil {
		t.Fatal(err)
	}
	nested := []string{filepath.Join("identity", "cert.pem"), filepath.Join("identity", "key.pem")}
	if want := append([]string{"host.json"}, nested...); !slices.Equal(m.Copied, want) {
		t.Fatalf("migration %+v", m)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(to, "host.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["certPath"] != filepath.Join(to, nested[0]) || cfg["keyPath"] != filepath.Join(to, nested[1]) {
		t.Errorf("identity paths %v, %v", cfg["certPath"], cfg["keyPath"])
	}
	if read(t, filepath.Join(to, nested[0])) != "CERT" || read(t, filepath.Join(to, nested[1])) != "KEY" {
		t.Error("identity files not copied")
	}
}

// TestMigrateConfigMissingNestedIdentity: host.json naming a certificate
// below the config directory that is not there fails the migration and
// writes nothing.
func TestMigrateConfigMissingNestedIdentity(t *testing.T) {
	noLock(t)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "host")
	id := filepath.Join(from, "identity")
	hostJSON, _ := json.Marshal(map[string]any{
		"certPath": filepath.Join(id, "cert.pem"), "keyPath": filepath.Join(id, "key.pem"),
	})
	writeFiles(t, from, map[string]string{"host.json": string(hostJSON), "paired-clients.json": "{}"})
	writeFiles(t, id, map[string]string{"key.pem": "KEY"})
	if _, err := MigrateConfig(from, to); err == nil || !strings.Contains(err.Error(), filepath.Join("identity", "cert.pem")) {
		t.Fatalf("err = %v, want one naming identity/cert.pem", err)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("destination touched: %v", err)
	}
}

// TestMigrateConfigOutsideIdentity: identity files outside the config
// directory stay where they are when present, and fail the migration with
// nothing written when missing.
func TestMigrateConfigOutsideIdentity(t *testing.T) {
	noLock(t)
	from, elsewhere := t.TempDir(), t.TempDir()
	cert, key := filepath.Join(elsewhere, "cert.pem"), filepath.Join(elsewhere, "key.pem")
	hostJSON, _ := json.Marshal(map[string]any{"hostID": "abc", "certPath": cert, "keyPath": key})
	writeFiles(t, from, map[string]string{"host.json": string(hostJSON)})
	writeFiles(t, elsewhere, map[string]string{"cert.pem": "CERT"})

	to := filepath.Join(t.TempDir(), "host")
	if _, err := MigrateConfig(from, to); err == nil || !strings.Contains(err.Error(), key) {
		t.Fatalf("err = %v, want one naming %s", err, key)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("destination touched: %v", err)
	}

	writeFiles(t, elsewhere, map[string]string{"key.pem": "KEY"})
	if _, err := MigrateConfig(from, to); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(to, "host.json")) != string(hostJSON) {
		t.Errorf("host.json rewritten: %s", read(t, filepath.Join(to, "host.json")))
	}
}
