package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const precompVersion = "0.4.7"

type app struct{ root string }

func (a app) cache() string { return filepath.Join(a.root, ".cache", "litematic") }

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func platform() (name, member, hash string, err error) {
	if runtime.GOARCH == "amd64" {
		switch runtime.GOOS {
		case "windows":
			return "precomp.exe", "windows/precomp.exe", "aabca1ee4eebc1e6ddcee5cb0b654c1c82c26daa1dbcb63f6e5279852826515d", nil
		case "linux":
			return "precomp", "linux/precomp", "6a5289ba81ea658e8e7984bf32791635f53b8e7cee4aafc26b853c7cd5b018f8", nil
		}
	}
	return "", "", "", fmt.Errorf("自动安装仅支持 Windows/Linux x64；其他平台请设置 OPENST_PRECOMP_BIN 指向 Precomp %s", precompVersion)
}

func (a app) toolPath() (string, error) {
	if custom := os.Getenv("OPENST_PRECOMP_BIN"); custom != "" {
		filename, err := filepath.Abs(custom)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(filename)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("OPENST_PRECOMP_BIN 不是普通文件")
		}
		return filename, nil
	}
	name, _, hash, err := platform()
	if err != nil {
		return "", err
	}
	filename := filepath.Join(a.cache(), "precomp-"+precompVersion, name)
	data, err := readFile(filename)
	if err != nil {
		return "", fmt.Errorf("请先运行 litematic install: %w", err)
	}
	if digest(data) != hash {
		return "", fmt.Errorf("Precomp 可执行文件校验失败，请重新安装")
	}
	return filename, nil
}

// Retain only bounded diagnostic output; never forward native output to filter stdout.
type limitedLog struct{ bytes.Buffer }

func (b *limitedLog) Write(p []byte) (int, error) {
	n := len(p)
	if left := 1024*1024 - b.Len(); left > 0 {
		if len(p) > left {
			p = p[:left]
		}
		_, _ = b.Buffer.Write(p)
	}
	return n, nil
}

func (a app) precomp(directory string, args ...string) error {
	tool, err := a.toolPath()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, tool, args...)
	command.Dir = directory
	var stdout, stderr limitedLog
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("Precomp 失败: %w: %s %s", err, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "Precomp v"+precompVersion) {
		return fmt.Errorf("需要 Precomp %s", precompVersion)
	}
	return nil
}

func (a app) temporary() (string, error) {
	if err := os.MkdirAll(a.cache(), 0755); err != nil {
		return "", err
	}
	return os.MkdirTemp(a.cache(), "tmp-")
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("数据超过处理上限 (%d bytes)", limit)
	}
	return data, nil
}

func readFile(filename string) ([]byte, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readLimited(file, maxFileSize)
}
