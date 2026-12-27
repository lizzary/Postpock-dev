// Package tui is PostPock's terminal: the Bubble Tea interface the server shows by default.
//
// Every page has a band of night sky at the top, painted in the brushwork of the web app's Starry Night, and a
// command line at the bottom. The home page shows the mark (a denim pocket keeping a crescent moon, whose moon rises
// while the server starts and sinks while it stops), the state and address, the platforms as stars, the library,
// access and indexing at a glance, and the tasks. The log, the tasks, the addresses with a code for phones, and the
// list of commands are pages of their own, reached with /log, /tasks, /access and /help.
//
// The package draws and handles keys only. It reads the server's state through App and gives it the few commands
// the terminal offers; it never touches the database or the domain modules. tools/tuipreview runs it on made-up
// state.
package tui
