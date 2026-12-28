package main

import (
	"flag"
	"fmt"
	"os"

	"postpock"
	"postpock/internal/app"
	"postpock/internal/doctext"
	"postpock/internal/gpu"
	"postpock/internal/host"
)

func main() {
	if gpu.IsWorker() {
		os.Exit(gpu.RunWorker())
	}
	if doctext.IsWorker() {
		os.Exit(doctext.RunWorker())
	}
	noTUI := flag.Bool("no_tui", false, "print logs and read commands without the terminal UI")
	showVersion := flag.Bool("version", false, "print the PostPock version and exit")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println(postpock.Version())
		return
	}
	dir, err := host.ProgramDir()
	if err == nil {
		err = app.Run(dir, postpock.Version(), *noTUI)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "PostPock:", err)
		os.Exit(1)
	}
}
