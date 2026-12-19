package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func (a app) run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("用法：litematic install|setup|restore|verify|prepare|history|export|decode|clean|smudge")
	}
	if args[0] != "clean" && args[0] != "smudge" {
		return a.runCommand(args)
	}
	if len(args) != 1 {
		return fmt.Errorf("clean/smudge 不接受参数")
	}
	data, err := readLimited(os.Stdin, maxFileSize)
	if err != nil {
		return err
	}
	if args[0] == "clean" {
		data, err = a.encode(data)
	} else {
		data, err = a.decode(data)
	}
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(data)
	return err
}

func (a app) runCommand(args []string) error {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var archive, revision, relative, input, output string
	switch args[0] {
	case "install", "setup":
		flags.StringVar(&archive, "archive", "", "本地 Precomp ZIP（可选）")
	case "export":
		flags.StringVar(&revision, "rev", "", "Git 修订")
		flags.StringVar(&relative, "path", "", "仓库内文件路径")
		flags.StringVar(&output, "output", "", "输出文件（拒绝覆盖）")
	case "decode":
		flags.StringVar(&input, "input", "", "输入文件")
		flags.StringVar(&output, "output", "", "输出文件（拒绝覆盖）")
	case "history":
		flags.StringVar(&output, "output", filepath.Join(a.cache(), "downloads"), "缓存内的历史导出目录")
	case "restore", "verify", "prepare":
	default:
		return fmt.Errorf("未知命令: %s", args[0])
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("不接受额外位置参数")
	}
	switch args[0] {
	case "install":
		filename, err := a.installTool(archive)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Precomp %s: %s\n", precompVersion, filename)
	case "setup":
		count, err := a.setup(archive)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "已安装本仓库过滤器；还原 %d 个工作区投影。\n", count)
	case "restore":
		count, err := a.restoreWorkingTree()
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "还原 %d 个工作区投影。\n", count)
	case "verify":
		converted, passthrough, err := a.verifyWorkingTree()
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "逐字节验证通过：预处理 %d 个，原样保留 %d 个。\n", converted, passthrough)
	case "history":
		manifest, err := a.exportHistory(output)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Exported %d historical blobs across %d revisions to %s\n", len(manifest.Files), len(manifest.Revisions), output)
	case "prepare":
		if err := a.prepareDownloads(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Prepared original current and historical projections.")
	case "export", "decode":
		var data []byte
		var err error
		if args[0] == "export" {
			data, err = a.exportRevision(revision, relative)
		} else {
			if input == "" {
				return fmt.Errorf("decode 需要 --input")
			}
			data, err = readFile(input)
			if err == nil {
				data, err = a.decode(data)
			}
		}
		if err != nil {
			return err
		}
		if output == "" {
			_, err = os.Stdout.Write(data)
			return err
		}
		file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		_, writeErr := file.Write(data)
		closeErr := file.Close()
		if writeErr != nil {
			_ = os.Remove(output)
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
		fmt.Fprintf(os.Stderr, "已导出 %d 字节，SHA-256 %s\n", len(data), digest(data))
	}
	return nil
}

func main() {
	root, err := os.Getwd()
	if err == nil {
		err = (app{root}).run(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
