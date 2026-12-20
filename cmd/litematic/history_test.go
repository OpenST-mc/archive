package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func historyFixture(t *testing.T) app {
	t.Helper()
	source := testApp(t)
	tool, err := source.toolPath()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENST_PRECOMP_BIN", tool)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	global := "/dev/null"
	if runtime.GOOS == "windows" {
		global = "NUL"
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		t.Setenv(key, "")
	}
	// Unset empty Git path variables, which Git otherwise treats as explicit paths.
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		_ = os.Unsetenv(key)
	}
	directory, err := os.MkdirTemp(source.cache(), "history-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Error(err)
		}
	})
	a := app{directory}
	r := runner{a.root, os.Environ()}
	r.run(t, "git", "init", "--quiet")
	r.run(t, "git", "config", "user.name", "Test")
	r.run(t, "git", "config", "user.email", "test@example.invalid")
	return a
}

func commitFixture(t *testing.T, a app) string {
	t.Helper()
	r := runner{a.root, os.Environ()}
	r.run(t, "git", "add", "--all")
	r.run(t, "git", "commit", "--quiet", "-m", "Fixture revision")
	return string(bytes.TrimSpace(r.run(t, "git", "rev-parse", "HEAD")))
}

func TestHistoryExportsOriginalsAcrossEditsRenamesAndDeletion(t *testing.T) {
	a := historyFixture(t)
	original, stored, _ := golden(t)
	oldPath, renamed := "中文 空格/投影 [1].litematic", "new/name.litematic"
	zipPath := "world.litematic"
	zip := []byte("PK\x03\x04world-data")
	writeFixture(t, filepath.Join(a.root, oldPath), original)
	writeFixture(t, filepath.Join(a.root, zipPath), zip)
	first := commitFixture(t, a)
	writeFixture(t, filepath.Join(a.root, oldPath), stored)
	second := commitFixture(t, a)
	want := map[string][]byte{first: original, second: original}
	for edit := byte(1); edit <= 2; edit++ {
		reader, err := gzip.NewReader(bytes.NewReader(original))
		if err != nil {
			t.Fatal(err)
		}
		nbt, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		_ = reader.Close()
		nbt[len(nbt)-2] ^= edit
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		_, _ = writer.Write(nbt)
		_ = writer.Close()
		changed, err := a.encode(compressed.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(a.root, oldPath), changed)
		want[commitFixture(t, a)] = bytes.Clone(compressed.Bytes())
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(a.root, renamed)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(a.root, oldPath), filepath.Join(a.root, renamed)); err != nil {
		t.Fatal(err)
	}
	renameCommit := commitFixture(t, a)
	if err := os.Remove(filepath.Join(a.root, renamed)); err != nil {
		t.Fatal(err)
	}
	head := commitFixture(t, a)
	output := filepath.Join(a.cache(), "downloads")
	manifest, err := a.exportHistory(output)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Revision != head || len(manifest.Revisions) != 6 {
		t.Fatalf("incomplete history: %+v", manifest.Revisions)
	}
	for revision, expected := range want {
		file := manifest.Files[manifest.Trees[manifest.Revisions[revision]][oldPath]]
		if file.SHA256 != digest(expected) || file.Size != len(expected) {
			t.Fatalf("metadata mismatch: %s", revision)
		}
		data, err := os.ReadFile(filepath.Join(output, "assets", file.SHA256))
		if err != nil {
			t.Fatal(err)
		}
		requireBytes(t, data, expected)
	}
	if manifest.Trees[manifest.Revisions[renameCommit]][renamed] == "" {
		t.Fatal("renamed history missing")
	}
	if manifest.Trees[manifest.Revisions[head]][renamed] != "" {
		t.Fatal("deleted file substituted")
	}
	entries, err := os.ReadDir(filepath.Join(output, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("expected 3 original payloads + ZIP, got %d assets", len(entries))
	}
	before, err := os.ReadFile(filepath.Join(output, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.exportHistory(output); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(output, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, after, before)
	var decoded downloadManifest
	if err := json.Unmarshal(after, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, err := a.exportHistory(a.root); err == nil {
		t.Fatal("accepted output outside cache")
	}
}

func TestHistoryRejectsShallowAndCorruptStorage(t *testing.T) {
	a := historyFixture(t)
	_, stored, _ := golden(t)
	writeFixture(t, filepath.Join(a.root, "bad.litematic"), stored[:headerSize])
	head := commitFixture(t, a)
	output := filepath.Join(a.cache(), "downloads")
	if _, err := a.exportHistory(output); err == nil {
		t.Fatal("published corrupt stored bytes")
	}
	writeFixture(t, filepath.Join(a.root, ".git", "shallow"), []byte(head+"\n"))
	if _, err := a.exportHistory(output); err == nil {
		t.Fatal("accepted incomplete history")
	}
}

func TestPrepareRestoresCurrentContentAndRejectsLocalChanges(t *testing.T) {
	a := historyFixture(t)
	original, stored, _ := golden(t)
	filename := filepath.Join(a.root, "current.litematic")
	writeFixture(t, filename, stored)
	commitFixture(t, a)
	if err := a.prepareDownloads(); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, restored, original)
	if _, err := a.git("config", "--local", "--get", "filter.openst-litematic.clean"); err == nil {
		t.Fatal("prepare configured Git")
	}
	changed := bytes.Clone(original)
	changed[4] ^= 1
	writeFixture(t, filename, changed)
	if err := a.prepareDownloads(); err == nil {
		t.Fatal("published local changes not present in the pinned revision")
	}
	restored, err = os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	requireBytes(t, restored, changed)
}
