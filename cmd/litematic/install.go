package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const releaseURL = "https://github.com/schnaader/precomp-cpp/releases/download/v0.4.7/precomp.zip"
const archiveSHA256 = "fcd308310135cdc1ae25b45288bcc5201f9cabf5a9e707cfb33b0f99c548de0b"

func (a app) installTool(archivePath string) (string, error) {
	if os.Getenv("OPENST_PRECOMP_BIN") != "" {
		return a.toolPath()
	}
	if archivePath == "" {
		if cached, err := a.toolPath(); err == nil {
			return cached, nil
		}
	}
	name, member, hash, err := platform()
	if err != nil {
		return "", err
	}
	var archive []byte
	if archivePath != "" {
		archive, err = readFile(archivePath)
	} else {
		client := &http.Client{Timeout: 60 * time.Second}
		response, requestErr := client.Get(releaseURL)
		if requestErr != nil {
			return "", requestErr
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return "", fmt.Errorf("Precomp 下载失败: %s", response.Status)
		}
		archive, err = readLimited(response.Body, maxFileSize)
	}
	if err != nil {
		return "", err
	}
	if digest(archive) != archiveSHA256 {
		return "", fmt.Errorf("Precomp 发布包 SHA-256 不匹配")
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return "", err
	}
	// Open only the pinned member; never extract archive-controlled paths.
	file, err := reader.Open(member)
	if err != nil {
		return "", err
	}
	defer file.Close()
	executable, err := readLimited(file, maxFileSize)
	if err != nil {
		return "", err
	}
	if digest(executable) != hash {
		return "", fmt.Errorf("Precomp 条目 SHA-256 不匹配")
	}
	filename := filepath.Join(a.cache(), "precomp-"+precompVersion, name)
	return filename, atomicWrite(filename, executable, 0755)
}

func atomicWrite(filename string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(filename), ".litematic-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(file.Name(), mode); err != nil {
		return err
	}
	return os.Rename(file.Name(), filename)
}

// Copy even a `go run` executable into a stable location for future Git calls.
func (a app) installFilterBinary() (string, error) {
	current, err := os.Executable()
	if err != nil {
		return "", err
	}
	name := "litematic"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	installed := filepath.Join(a.cache(), "bin", name)
	source, err := os.Stat(current)
	if err != nil {
		return "", err
	}
	if target, err := os.Stat(installed); err == nil && os.SameFile(source, target) {
		return installed, nil
	}
	data, err := readFile(current)
	if err != nil {
		return "", err
	}
	return installed, atomicWrite(installed, data, 0755)
}
