package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type downloadFile struct {
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type downloadManifest struct {
	Version   int                          `json:"version"`
	Revision  string                       `json:"revision"`
	Revisions map[string]string            `json:"revisions"`
	Trees     map[string]map[string]string `json:"trees"`
	Files     map[string]downloadFile      `json:"files"`
}

func validDownloadPath(name string) bool {
	if strings.ContainsAny(name, "\\:\x00\r\n") || strings.HasPrefix(name, "/") {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	for _, c := range name {
		if c < 32 || c == 127 {
			return false
		}
	}
	return strings.EqualFold(filepath.Ext(name), ".litematic")
}

func (a app) exportTree(tree, stage string, manifest *downloadManifest) error {
	listing, err := a.git("ls-tree", "-r", "-z", "--full-tree", tree)
	if err != nil {
		return err
	}
	files := make(map[string]string)
	for _, record := range bytes.Split(listing, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(record), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 {
			return fmt.Errorf("invalid Git tree record")
		}
		if !strings.EqualFold(filepath.Ext(name), ".litematic") {
			continue
		}
		if !validDownloadPath(name) || fields[0] != "100644" && fields[0] != "100755" || fields[1] != "blob" {
			return fmt.Errorf("unsupported litematic tree entry: %q", name)
		}
		blobID := fields[2]
		files[name] = blobID
		if _, exists := manifest.Files[blobID]; exists {
			continue
		}
		blob, err := a.git("cat-file", "blob", blobID)
		if err != nil {
			return err
		}
		original, err := a.decode(blob)
		if err != nil {
			return fmt.Errorf("restore %s (%s): %w", name, blobID, err)
		}
		file := downloadFile{digest(original), len(original)}
		manifest.Files[blobID] = file
		if err := os.WriteFile(filepath.Join(stage, "assets", file.SHA256), original, 0644); err != nil {
			return err
		}
	}
	manifest.Trees[tree] = files
	return nil
}

func (a app) exportHistory(output string) (*downloadManifest, error) {
	cache, err := filepath.Abs(a.cache())
	if err != nil {
		return nil, err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(output) != cache {
		return nil, fmt.Errorf("history output must be a direct child directory of %s", cache)
	}
	shallow, err := a.git("rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(shallow)) != "false" {
		return nil, fmt.Errorf("complete Git history required; fetch --unshallow first")
	}
	revision, err := a.git("rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return nil, err
	}
	head := strings.TrimSpace(string(revision))
	listing, err := a.git("log", "--format=%H %T", head)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cache, 0755); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(cache, "history-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if err := os.Mkdir(filepath.Join(stage, "assets"), 0755); err != nil {
		return nil, err
	}
	manifest := &downloadManifest{1, head, make(map[string]string), make(map[string]map[string]string), make(map[string]downloadFile)}
	for _, line := range strings.Split(strings.TrimSpace(string(listing)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("invalid Git history record")
		}
		commit, tree := fields[0], fields[1]
		manifest.Revisions[commit] = tree
		if _, exists := manifest.Trees[tree]; !exists {
			if err := a.exportTree(tree, stage, manifest); err != nil {
				return nil, err
			}
		}
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(stage, "manifest.json"), data, 0644); err != nil {
		return nil, err
	}
	// Publish immutable assets before the manifest, without removing files that
	// another build or local download may currently be reading.
	if err := os.MkdirAll(filepath.Join(output, "assets"), 0755); err != nil {
		return nil, err
	}
	for _, file := range manifest.Files {
		asset, err := readFile(filepath.Join(stage, "assets", file.SHA256))
		if err != nil {
			return nil, err
		}
		if err := publishDownload(filepath.Join(output, "assets", file.SHA256), asset); err != nil {
			return nil, err
		}
	}
	if err := publishDownload(filepath.Join(output, "manifest.json"), data); err != nil {
		return nil, err
	}
	return manifest, nil
}

func publishDownload(filename string, data []byte) error {
	if existing, err := readFile(filename); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	if err := atomicWrite(filename, data, 0644); err != nil {
		// A concurrent publisher may have installed the same complete file.
		if existing, readErr := readFile(filename); readErr == nil && bytes.Equal(existing, data) {
			return nil
		}
		return err
	}
	return nil
}

func (a app) prepareDownloads() error {
	if _, err := a.installTool(""); err != nil {
		return err
	}
	if _, err := a.restoreWorkingTree(); err != nil {
		return err
	}
	manifest, err := a.exportHistory(filepath.Join(a.cache(), "downloads"))
	if err != nil {
		return err
	}
	for name, blob := range manifest.Trees[manifest.Revisions[manifest.Revision]] {
		data, err := readFile(filepath.Join(a.root, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		file := manifest.Files[blob]
		if len(data) != file.Size || digest(data) != file.SHA256 {
			return fmt.Errorf("working projection differs from pinned revision: %s", name)
		}
	}
	return nil
}
