// Command tuipreview runs PostPock's terminal on made-up state, to work on its look without the server.
//
//	go run ./tools/tuipreview                 a running server with a few tasks
//	go run ./tools/tuipreview -scene start    starting up, then running
//	go run ./tools/tuipreview -lang zh-CN     in Chinese
//
// Scenes: running, start, quiet, trouble, busy. The commands work on the made-up state: /mcp off turns MCP off,
// /quit goes through the shutdown, and so on.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"postpock/internal/tui"
)

func main() {
	scene := flag.String("scene", "running", "running, start, quiet, trouble or busy")
	lang := flag.String("lang", "en", "en or zh-CN")
	flag.Parse()
	if !contains(scenes, *scene) {
		fmt.Fprintf(os.Stderr, "unknown scene %q; one of %s\n", *scene, strings.Join(scenes, ", "))
		os.Exit(2)
	}
	ctx, stop := context.WithCancel(context.Background())
	app := newApp(*scene, *lang, stop)
	go app.live(ctx)
	if err := tui.Run(ctx, app); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var scenes = []string{"running", "start", "quiet", "trouble", "busy"}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
