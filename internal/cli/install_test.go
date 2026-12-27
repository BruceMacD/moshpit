package cli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Serve local release files to both the standalone installer and the actual
// update command. The first "release" is this executable running TestMain.
func TestInstallAndUpdate(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "test home")
	bin := filepath.Join(home, ".local", "bin")
	pit, moshpit := filepath.Join(bin, "pit"), filepath.Join(bin, "moshpit")
	data := filepath.Join(root, "data")
	t.Setenv("HOME", home)
	t.Setenv("PIT_DATA_DIR", data)
	t.Setenv("MOSHPIT_TEST_CLI", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("FIXTURE", root)
	t.Setenv("PATH", root+":"+bin+":"+os.Getenv("PATH"))

	write := func(path string, body []byte) {
		t.Helper()
		if err := os.WriteFile(path, body, 0755); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	write(filepath.Join(root, "uname"), []byte(`#!/bin/sh
case "$1" in
  -s) echo Linux ;;
  -m) echo x86_64 ;;
esac
`))
	write(filepath.Join(root, "curl"), []byte(`#!/bin/sh
for url do :; done
base=https://github.com/BruceMacD/moshpit/releases
case "$url" in
  "$base/latest/download/checksums.txt") cat "$FIXTURE/checksums.txt" ;;
  "$base/download/$TAG/moshpit-$TAG-linux-amd64") cat "$FIXTURE/binary" ;;
  *) echo "Unexpected URL $url" >&2; exit 1 ;;
esac
`))
	manifest := filepath.Join(root, "checksums.txt")
	asset := filepath.Join(root, "binary")
	release := func(tag string, body []byte) {
		t.Helper()
		t.Setenv("TAG", tag)
		write(asset, body)
		write(manifest, fmt.Appendf(nil, "%x  moshpit-%s-linux-amd64\n", sha256.Sum256(body), tag))
	}
	installer := read("../../scripts/install.sh")
	run := func(success bool, want string, name string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), name, args...)
		if name == "sh" {
			cmd.Stdin = bytes.NewReader(installer)
		}
		out, err := cmd.CombinedOutput()
		if (err == nil) != success || !strings.Contains(string(out), want) {
			t.Fatalf("%s %v: got %v, %s, want %q (success %t)", name, args, err, out, want, success)
		}
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run(false, "Could not fetch", "sh")
	if _, err := os.Stat(bin); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created install directory without a release")
	}
	release("v1.0.0", read(exe))
	run(true, "Installed Moshpit v1.0.0", "sh")
	if dest, err := os.Readlink(pit); err != nil || dest != "moshpit" {
		t.Fatalf("pit link = %q, %v", dest, err)
	}
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	run(true, "already installed", moshpit, "update")
	run(false, "original install method", exe, "update")

	release("v1.1.0", []byte("new release"))
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	run(false, "Download failed", pit, "update")
	write(asset, []byte("damaged"))
	run(false, "Checksum mismatch", pit, "update")
	if entries, err := os.ReadDir(bin); err != nil || len(entries) != 2 {
		t.Fatalf("unexpected files after failed update: %v, %v", entries, err)
	}
	write(asset, []byte("new release"))
	run(true, "Installed Moshpit v1.1.0", pit, "update")
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("update touched the server data directory")
	}
	run(true, "already installed", "sh")
	write(manifest, bytes.Repeat(read(manifest), 2))
	run(false, "Expected one checksum", "sh")
	write(manifest, []byte("malformed"))
	run(false, "Expected one checksum", "sh")

	release("v1.2.0", []byte("next release"))
	if err := os.Remove(pit); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", pit); err != nil {
		t.Fatal(err)
	}
	run(false, "Refusing to replace", "sh")
	if err := os.Remove(pit); err != nil {
		t.Fatal(err)
	}
	write(pit, []byte("other"))
	run(false, "Existing installation", "sh")
	if string(read(pit)) != "other" || string(read(moshpit)) != "new release" {
		t.Fatal("replaced an existing command")
	}
}
