package main

import (
	"flag"
	"fmt"
	"os"

	"postpock/internal/app"
	"postpock/internal/host"
)

var version = "dev"

func main() {
	noTUI := flag.Bool("no_tui", false, "print logs and read commands without the terminal UI")
	showVersion := flag.Bool("version", false, "print the PostPock version and exit")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *showVersion {
		fmt.Println(version)
		return
	}
	dir, err := host.ProgramDir()
	if err == nil {
		err = app.Run(dir, version, *noTUI)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "PostPock:", err)
		os.Exit(1)
	}
}
