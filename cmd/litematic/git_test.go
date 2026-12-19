package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type runner struct {
	directory string
	env       []string
}

func (r runner) command(program string, args ...string) *exec.Cmd {
	command := exec.Command(program, args...)
	command.Dir, command.Env = r.directory, r.env
	return command
}

func (r runner) run(t *testing.T, program string, args ...string) []byte {
	t.Helper()
	command := r.command(program, args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	data, err := command.Output()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", program, args, err, stderr.String())
	}
	return data
}

func (r runner) fail(t *testing.T, program string, args ...string) {
	t.Helper()
	if data, err := r.command(program, args...).CombinedOutput(); err == nil {
		t.Fatalf("expected failure: %s %v\n%s", program, args, data)
	}
}

func writeFixture(t *testing.T, filename string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func requireBytes(t *testing.T, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("byte mismatch: got %d bytes, want %d", len(got), len(want))
	}
}

func TestGitIntegration(t *testing.T) {
	a := testApp(t)
	tool, err := a.toolPath()
	if err != nil {
		t.Fatal(err)
	}
	// Space, Unicode and apostrophe exercise Git's shell quoting on both platforms.
	directory, err := os.MkdirTemp(a.cache(), "git 中文 test '-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Error(err)
		}
	})
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") && !strings.EqualFold(key, "OPENST_PRECOMP_BIN") {
			env = append(env, entry)
		}
	}
	global := "/dev/null"
	if runtime.GOOS == "windows" {
		global = "NUL"
	}
	env = append(env, "OPENST_PRECOMP_BIN="+tool, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+global,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
	r := runner{directory, env}
	binary := filepath.Join(directory, ".cache", "cli")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := runner{a.root, env}
	build.run(t, "go", "build", "-buildvcs=false", "-o", binary, "./cmd/litematic")
	original, stored, _ := golden(t)
	relative := "中文 空格/投影 [1].litematic"
	filename := filepath.Join(directory, filepath.FromSlash(relative))
	writeFixture(t, filename, original)
	r.run(t, "git", "init", "--quiet")
	r.run(t, "git", "add", "--", relative)
	r.run(t, "git", "commit", "--quiet", "-m", "Original raw revision")
	old := strings.TrimSpace(string(r.run(t, "git", "rev-parse", "HEAD")))
	r.run(t, binary, "install")
	r.fail(t, "git", "config", "--local", "--get", "filter.openst-litematic.clean")
	r.run(t, binary, "setup")
	writeFixture(t, filepath.Join(directory, ".gitattributes"), []byte("*.litematic filter=openst-litematic -text -merge\n"))
	r.run(t, "git", "add", "--", ".gitattributes")
	r.run(t, "git", "add", "--renormalize", "--", relative)
	r.run(t, "git", "commit", "--quiet", "-m", "Use reversible storage")
	requireBytes(t, r.run(t, "git", "show", "HEAD:"+relative), stored)
	working, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, working, original)
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	r.run(t, "git", "checkout", "--", relative)
	working, err = os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, working, original)
	requireBytes(t, r.run(t, "git", "status", "--porcelain", "--untracked-files=no"), nil)
	for _, rev := range []string{old, "HEAD"} {
		requireBytes(t, r.run(t, binary, "export", "--rev", rev, "--path", relative), original)
	}
	output := filepath.Join(directory, "saved version.litematic")
	r.run(t, binary, "export", "--rev", "HEAD", "--path", relative, "--output", output)
	r.fail(t, binary, "export", "--rev", "HEAD", "--path", relative, "--output", output)
	r.fail(t, binary, "export", "--rev", "HEAD", "--path", "../outside.litematic")
	saved, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, saved, original)
	writeFixture(t, filepath.Join(directory, ".cache", "stored"), stored)
	requireBytes(t, r.run(t, binary, "decode", "--input", filepath.Join(directory, ".cache", "stored")), original)
	r.run(t, binary, "verify")
	if value := strings.TrimSpace(string(r.run(t, "git", "config", "--local", "--get", "filter.openst-litematic.required"))); value != "true" {
		t.Fatalf("required=%s", value)
	}

	// Simulate a fresh clone or GitHub raw: the unconfigured checkout has stored bytes.
	r.run(t, "git", "config", "--local", "--remove-section", "filter.openst-litematic")
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	r.run(t, "git", "checkout", "--", relative)
	working, err = os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, working, stored)
	r.run(t, binary, "restore")
	working, err = os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, working, original)
	r.run(t, binary, "setup")
	// The installed filter remains usable after the executable used for setup disappears.
	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	r.run(t, "git", "checkout", "--", relative)
	working, err = os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, working, original)
	changed := bytes.Clone(original)
	changed[4] ^= 1 // Change gzip mtime while retaining a valid gzip/NBT stream.
	writeFixture(t, filename, changed)
	broken := runner{directory, nil}
	for _, entry := range env {
		if !strings.HasPrefix(entry, "OPENST_PRECOMP_BIN=") {
			broken.env = append(broken.env, entry)
		}
	}
	broken.env = append(broken.env, "OPENST_PRECOMP_BIN="+filepath.Join(directory, "missing-tool"))
	broken.fail(t, "git", "add", "--", relative)
	requireBytes(t, r.run(t, "git", "show", ":"+relative), stored)
}

func TestInstallerRejectsInvalidArchive(t *testing.T) {
	t.Setenv("OPENST_PRECOMP_BIN", "")
	a := app{t.TempDir()}
	archive := filepath.Join(a.root, "bad.zip")
	writeFixture(t, archive, []byte("not the pinned release"))
	if _, err := a.installTool(archive); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("invalid archive: %v", err)
	}
}
