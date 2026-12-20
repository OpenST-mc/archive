package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > maxFileSize-b.Len() {
		return 0, fmt.Errorf("Git 输出超过 128 MiB")
	}
	return b.Buffer.Write(p)
}

func (a app) git(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = a.root
	var stdout boundedOutput
	var stderr limitedLog
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("git: %w: %s", err, stderr.String())
	}
	return stdout.Bytes(), nil
}

func (a app) visitLitematics(visit func(string) error) error {
	return filepath.WalkDir(a.root, func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filename == a.root {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(filename), ".litematic") {
			return visit(filename)
		}
		return nil
	})
}

func (a app) restoreWorkingTree() (int, error) {
	count := 0
	err := a.visitLitematics(func(filename string) error {
		data, err := readFile(filename)
		if err != nil {
			return err
		}
		original, err := a.decode(data)
		if err != nil {
			return fmt.Errorf("%s: %w", filename, err)
		}
		if !isStored(data) {
			return nil
		}
		info, err := os.Stat(filename)
		if err != nil {
			return err
		}
		if err := atomicWrite(filename, original, info.Mode().Perm()); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

func (a app) verifyWorkingTree() (converted, passthrough int, err error) {
	err = a.visitLitematics(func(filename string) error {
		data, err := readFile(filename)
		if err != nil {
			return err
		}
		original, err := a.decode(data)
		if err != nil {
			return fmt.Errorf("%s: %w", filename, err)
		}
		stored, err := a.encode(original)
		if err != nil {
			return fmt.Errorf("%s: %w", filename, err)
		}
		restored, err := a.decode(stored)
		if err != nil {
			return fmt.Errorf("%s: %w", filename, err)
		}
		if !bytes.Equal(restored, original) {
			return fmt.Errorf("逐字节还原失败: %s", filename)
		}
		if isStored(stored) {
			converted++
		} else {
			passthrough++
		}
		return nil
	})
	return
}

func (a app) exportRevision(revision, relative string) ([]byte, error) {
	if revision == "" || relative == "" || strings.ContainsAny(relative, "\\:\x00\r\n") || path.IsAbs(relative) {
		return nil, fmt.Errorf("export 需要 --rev 和仓库内的 --path（使用 / 分隔）")
	}
	for _, segment := range strings.Split(relative, "/") {
		if segment == "." || segment == ".." || segment == "" {
			return nil, fmt.Errorf("无效的仓库内路径")
		}
	}
	commit, err := a.git("rev-parse", "--verify", "--end-of-options", revision+"^{commit}")
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(string(commit))
	if len(id) != 40 && len(id) != 64 {
		return nil, fmt.Errorf("无法解析提交")
	}
	for _, c := range id {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return nil, fmt.Errorf("无效的提交 ID")
		}
	}
	data, err := a.git("cat-file", "blob", id+":"+relative)
	if err != nil {
		return nil, err
	}
	return a.decode(data)
}

func (a app) setup(archive string) (int, error) {
	top, err := a.git("rev-parse", "--show-toplevel")
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(strings.TrimSpace(string(top)))
	if err != nil {
		return 0, err
	}
	root, err := os.Stat(a.root)
	if err != nil {
		return 0, err
	}
	if !os.SameFile(info, root) {
		return 0, fmt.Errorf("setup 必须从目标仓库根目录运行")
	}
	if _, err := a.installTool(archive); err != nil {
		return 0, err
	}
	binary, err := a.installFilterBinary()
	if err != nil {
		return 0, err
	}
	if strings.ContainsAny(binary, "\r\n") {
		return 0, fmt.Errorf("过滤器路径不能包含换行")
	}
	quoted := "'" + strings.ReplaceAll(filepath.ToSlash(binary), "'", "'\\''") + "'"
	for _, setting := range [][2]string{{"clean", quoted + " clean"}, {"smudge", quoted + " smudge"}, {"required", "true"}} {
		if _, err := a.git("config", "--local", "filter.openst-litematic."+setting[0], setting[1]); err != nil {
			return 0, err
		}
	}
	return a.restoreWorkingTree()
}
