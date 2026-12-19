package main

import (
	"fmt"
	"os"
)

func (a app) run(args []string) error {
	if len(args) != 1 || (args[0] != "clean" && args[0] != "smudge") {
		return fmt.Errorf("用法：litematic clean|smudge")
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
