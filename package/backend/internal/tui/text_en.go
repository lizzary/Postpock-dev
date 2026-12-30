package tui

import (
	"fmt"
	"strings"
	"time"
)

var en = text{
	placeholder: "Type / for commands",
	yesNo:       "Enter yes · Esc no",
	pageTitles:  [5]string{"Home", "Log", "Tasks", "Access", "Commands"},

	phases:     [3]string{"Starting", "Running", "Stopping"},
	startSteps: [3]string{"Opening the database…", "Starting the services…", "Opening the port…"},
	stopSteps:  [4]string{"Finishing requests…", "Stopping tasks…", "Closing browsers and models…", "Closing the database…"},
	stopAgain:  "/quit again stops at once",
	portMoved: func(wanted, port int) string {
		return fmt.Sprintf("Port %d was taken, so PostPock uses %d", wanted, port)
	},
	since: func(clock string, up time.Duration) string {
		return "since " + clock + " · up " + spanEN(up)
	},
	connection: [3]string{"not connected", "connected", "connection expired"},

	libraryDown: "Database unavailable",
	libraryFix:  "Choose another folder in the web app’s settings.",
	problems: [4]string{
		"The file is not a valid PostPock database.",
		"It is on a network drive, which PostPock cannot use.",
		"PostPock cannot read or write the folder.",
		"The folder could not be opened.",
	},
	apiOnly: "API only",
	webReasons: [3]string{
		"There is no frontend folder next to postpock.exe, so the web app cannot open.",
		"The frontend folder has no index.html, so the web app cannot open.",
		"The frontend folder could not be read:",
	},

	library: "Database", access: "Access", engine: "Engine", platforms: "Platforms",
	postsBy: func(posts, authors int) string {
		return plural(posts, "post", "posts") + " from " + plural(authors, "author", "authors")
	},
	filesSize:     func(files int, size string) string { return plural(files, "file", "files") + " · " + size },
	counting:      "measuring its size…",
	reach:         [2]string{"This computer only", "This computer and the network"},
	reachAfter:    [2]string{"This computer only after a restart", "The network too after a restart"},
	password:      [2]string{"No password", "Password on"},
	mcp:           [2]string{"MCP off", "MCP on"},
	engineMissing: "ONNX Runtime is missing",
	noModel:       "No model in memory",
	inUse:         "in use",
	idle:          func(d time.Duration) string { return "idle " + spanEN(d) },

	tasks: "Tasks", noTasks: "No tasks", canceled: "Canceled",
	running: "Running", waitingTasks: "Queued", finished: "Finished",
	listSep: ", ",
	taskCounts: func(running, queued int) string {
		var parts []string
		if running > 0 {
			parts = append(parts, fmt.Sprintf("%d running", running))
		}
		if queued > 0 {
			parts = append(parts, fmt.Sprintf("%d queued", queued))
		}
		return strings.Join(parts, " · ")
	},
	moreTasks: func(n int) string { return fmt.Sprintf("+ %d more · /tasks", n) },
	types: map[string]string{
		"status-check": "Status check", "sync": "Sync", "update-check": "Update check", "ingest": "Save post",
		"import": "Import posts",
		"index":  "Index", "export": "Export", "model-download": "Model download",
		"gpu-check": "GPU check", "gpu-install": "GPU runtime", "gpu-remove": "GPU removal",
		"snapshot-create": "Snapshot", "snapshot-load": "Snapshot restore",
		"snapshot-export": "Snapshot export", "snapshot-import": "Snapshot import",
	},
	stages: map[string]string{
		"checking":   "Checking GPU support",
		"connecting": "Checking the connection", "listing": "Reading post lists", "comparing": "Comparing with the database",
		"trial": "Trying the first posts", "downloading": "Downloading", "waiting": "Waiting for the platform",
		"preparing": "Preparing files", "extracting": "Reading documents", "indexing": "Indexing",
		"importing-posts": "Importing posts",
		"loading-model":   "Loading the model", "indexing-text": "Indexing text", "indexing-images": "Indexing images",
		"planning": "Planning the archive", "verifying": "Verifying", "installing": "Installing", "clearing": "Clearing old files",
		"scanning": "Looking for changes", "writing": "Writing objects", "loading": "Restoring files",
		"packing": "Packing", "reading": "Reading the file", "importing": "Importing", "committing": "Saving",
	},
	results: map[string]string{
		"available": "{n} available GPUs",
		"indexed":   "{n} indexed",
		"saved":     "{n} saved", "updated": "{n} updated", "skipped": "{n} skipped", "kept": "{n} kept for local edits",
		"failed": "{n} failed", "synced": "{n} synced", "unsynced": "{n} not synced", "unavailable": "{n} unavailable",
		"status-check.updated": "{n} with updates",
		"update-check.updated": "{n} with updates", "unchanged": "{n} unchanged", "hidden": "{n} no longer visible",
		"missing": "{n} not in the database", "posts": "{n} posts", "files": "{n} files", "bytes": "{n}",
		"changes": "{n} changes", "snapshots": "{n} snapshots",
	},
	errors: map[string]string{
		"modelRuntime": "ONNX Runtime unavailable",
		"notConnected": "{platform} is not connected", "connectionExpired": "{platform} connection expired",
		"incomplete": "Unrecognized platform response", "accountChanged": "Platform account changed",
		"browserWindow": "Could not start browser", "driverDownload": "Could not prepare browser driver", "browserMissing": "Browser not found",
		"gone": "Content removed", "noAccess": "Access denied", "fileUnavailable": "Article file unavailable",
		"network": "No network", "challenge": "{platform} asked for verification",
		"rateLimited": "{platform} limited requests", "diskFull": "Not enough disk space",
		"checksum": "A file failed its checksum", "modelGone": "The model was deleted",
		"modelMemory": "Not enough memory for the model", "modelMissing": "No index model",
		"gpuUnavailable": "The GPU is unavailable", "nothingSaved": "Nothing was saved",
		"nothing": "Nothing changed since the last snapshot", "busy": "PostPock was busy",
		"switching": "The database was being switched", "databaseUnavailable": "The database is unavailable",
		"internal": "Unexpected error · see /log", "conflict": "Changed meanwhile", "notFound": "No longer there",
		"invalid": "Invalid request", "tooLarge": "Content too large",
	},
	units:   [5]string{"", "posts", "files", "", "authors"},
	unitSep: " ",
	andMore: func(names string, shown, total int) string { return fmt.Sprintf("%s and %d more", names, total-shown) },
	authors: func(n int) string { return plural(n, "author", "authors") },
	queued: func(place int) string {
		if place <= 1 {
			return "queued · next"
		}
		return "queued · " + ordinal(place) + " in line"
	},
	waiting: func(platform, clock string) string { return "Waiting for " + platform + " until " + clock },
	left:    func(d time.Duration) string { return spanEN(d) + " left" },
	startedAt: func(clock string, ago time.Duration) string {
		if ago < time.Minute {
			return "started " + clock
		}
		return "started " + clock + " · running for " + spanEN(ago)
	},
	ranFrom: func(clock string, took time.Duration) string { return "started " + clock + " · took " + spanEN(took) },
	ago: func(at, now time.Time) string {
		switch d := now.Sub(at); {
		case d < 45*time.Second:
			return "just now"
		case d < time.Hour:
			return fmt.Sprintf("%d min ago", int(d.Minutes()+0.5))
		case sameDay(at, now):
			return at.Format("15:04")
		}
		return at.Format("Jan 2 15:04")
	},
	thePlatform: "The platform",

	levels:     [4]string{"debug", "info", "warn", "error"},
	levelWidth: 5,
	levelFrom: func(i int) string {
		return [4]string{"Everything", "Info and above", "Warnings and errors", "Errors only"}[i]
	},
	noLog: "Nothing logged yet",
	below: func(n int) string {
		if n == 0 {
			return "↓ End for the newest"
		}
		return fmt.Sprintf("↓ %d new · End", n)
	},

	addresses: "Addresses", thisComputer: "This computer", scan: "Scan with a phone to open",
	network: "Local network", noNetwork: "No network connection was found.", passwordTitle: "Password",
	networkState: [2]string{
		"Off: only this computer can open PostPock.",
		"On: phones, tablets and computers on the same network can open PostPock.",
	},
	networkAfter: [2]string{"Turns off when PostPock restarts.", "Turns on when PostPock restarts."},
	networkHint:  [2]string{"/server on", "/server off"},
	passwordState: [2]string{
		"Off: anyone who can reach PostPock can open it.",
		"On: every device signs in with the password.",
	},
	mcpState: [2]string{"Off", "On"},
	mcpHint:  [2]string{"/mcp on", "/mcp off"},

	keysHome:      "/help · Ctrl+C quit",
	keysLog:       "↑↓ PgUp PgDn scroll · End newest · Esc home",
	keysScroll:    "↑↓ PgUp PgDn scroll · Esc home",
	keysAccess:    "↑↓ another address · Esc home",
	commandsTitle: "Commands",
	keysTitle:     "Keys",
	keys: [][2]string{
		{"/", "Start a command; the menu narrows as you type"},
		{"Tab", "Complete the command"},
		{"Enter", "Run it"},
		{"↑ ↓", "Choose in the menu, scroll the page, or go back through earlier commands"},
		{"PgUp PgDn", "Scroll a page at a time"},
		{"Home End", "Go to the oldest or the newest entry of the log"},
		{"Esc", "Clear the line, or go back to the home page"},
		{"Ctrl+C", "Quit PostPock"},
	},
	commandDesc: map[string]string{
		"help": "All commands and keys", "home": "Back to the home page", "log": "The server’s log, from a level up",
		"tasks": "Running, queued and finished tasks", "access": "Addresses, server mode, password and MCP",
		"open": "Open PostPock in the browser", "server": "Let other devices on the network in, after a restart",
		"mcp": "Turn MCP on or off", "reset_pwd": "Turn password login off and sign every device out",
		"quit": "Stop PostPock",
	},
	argNames: map[string]string{"log": "level"},
	argDesc: map[string]string{
		"log debug": "Everything", "log info": "Info and above", "log warn": "Warnings and errors", "log error": "Errors only",
		"server on": "Open to the local network after a restart", "server off": "Only this computer after a restart",
		"mcp on": "Enable MCP", "mcp off": "Disable MCP",
	},
	unknown: func(line string) string { return "No command “" + line + "” · /help lists them" },
	usage: func(name string, args []string) string {
		if name == "log" {
			return "Use /log, or /log followed by " + strings.Join(args[:len(args)-1], ", ") + " or " + args[len(args)-1]
		}
		return "Use /" + name + " " + strings.Join(args, " or /"+name+" ")
	},
	failed:        func(err string) string { return "Failed: " + err },
	notYet:        "PostPock is not listening yet",
	opened:        "Opened in the browser",
	noPassword:    "There is no password to turn off",
	serverAlready: [2]string{"Server mode is already set to off", "Server mode is already set to on"},
	serverSaved:   [2]string{"Server mode turns off after a restart", "Server mode turns on after a restart"},
	serverKept:    [2]string{"Server mode stays off", "Server mode stays on"},
	mcpAlready:    [2]string{"MCP is already off", "MCP is already on"},
	mcpDone:       [2]string{"MCP disabled", "MCP enabled"},
	askReset:      "Turn off password login and sign every device out?",
	resetDone:     "Password login is off; every device was signed out",
	askQuit:       "Quit PostPock?",
	askQuitTasks: func(n int) string {
		return plural(n, "task is", "tasks are") + " not finished and will stop. Quit PostPock?"
	},
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return number(n) + " " + many
}

// spanEN writes a duration the way people say it: 45 s, 3 min, 2 h 14 min, 3 d 2 h.
func spanEN(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		if m := int(d.Minutes()) % 60; m > 0 {
			return fmt.Sprintf("%d h %d min", int(d.Hours()), m)
		}
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	if h := int(d.Hours()) % 24; h > 0 {
		return fmt.Sprintf("%d d %d h", int(d.Hours())/24, h)
	}
	return fmt.Sprintf("%d d", int(d.Hours())/24)
}
