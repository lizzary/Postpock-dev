package tui

import (
	"log/slog"
	"time"
)

// App is the server as the terminal sees it: the state to show, a signal when it changes, and the few commands the
// terminal can give. The app package implements it; the terminal never reaches the database or the domain modules.
//
// Every method returns at once. A command whose work takes time starts it in the background, and its outcome shows in
// later snapshots.
type App interface {
	// Snapshot returns the current state. The terminal asks for one whenever Changed fires and once a second.
	Snapshot() Snapshot
	// LogAfter returns the kept log entries whose Seq is greater than seq, oldest first. The app keeps the latest
	// 2000; LogAfter(0) returns all of them.
	LogAfter(seq uint64) []LogEntry
	// Changed delivers a value when the state or the log has changed. One value may stand for many changes.
	Changed() <-chan struct{}

	OpenBrowser() error          // open PostPock in the default browser of this computer (/open)
	SetServerMode(on bool) error // save server mode; it takes effect on the next start (/server)
	SetMCP(on bool) error        // change MCP availability immediately (/mcp)
	ResetPassword() error        // turn password login off and end every web session (/reset_pwd)
	Quit()                       // start a graceful shutdown; a second call stops at once (/quit)
}

// Snapshot is everything the terminal shows. The app builds a fresh value each time and does not change it afterwards.
type Snapshot struct {
	Language  string // the library's language setting, "zh-CN" or "en"; anything else shows English
	Service   Service
	Access    Access
	Library   Library
	Web       Web
	Platforms []Platform // the platforms that have a connector, in the order the web app shows them
	Runtime   Runtime
	Tasks     []Task // running and queued tasks in the scheduler's order, then finished ones, newest first
}

// Phase is where the server is in its life.
type Phase int

const (
	Starting Phase = iota
	Running
	Stopping
)

// Step is the step in progress while the server starts or stops (section 4.4 of the backend guide). The terminal is
// up before the library opens, so the steps begin there.
type Step int

const (
	StepLibrary Step = iota // starting: opening the library folder
	StepModules             // starting: setting up the modules
	StepListen              // starting: opening the port
)

const (
	StepRequests Step = iota // stopping: no new requests; the ones under way get up to 5 seconds
	StepTasks                // stopping: tasks are cancelled and get up to 10 seconds
	StepEngines              // stopping: closing the background browsers and the inference engine
	StepClose                // stopping: closing the library
)

// Service is the process itself.
type Service struct {
	Version string
	Phase   Phase
	Step    Step      // meaningful while Starting or Stopping
	Started time.Time // when the process started
	URL     string    // the address on this computer, such as http://127.0.0.1:6180; "" until the port is open
	Port    int
	Wanted  int // the configured port when it was taken and the server moved up from it; 0 when it was free
}

// Access is who can reach the server, and how.
type Access struct {
	ServerSaved bool      // server mode as saved in config.toml; it applies on the next start
	ServerOn    bool      // listening on every network interface right now
	Addresses   []Address // where other devices on the local network reach the server while ServerOn
	Password    bool      // opening PostPock needs the password
	MCP         bool      // enabled for incoming requests
	MCPURL      string    // empty when no MCP service is running
}

// Address is one network interface the server can be reached on.
type Address struct {
	Name     string // the interface as the system names it, such as "Wi-Fi"
	Wireless bool
	URL      string
}

// Library is the open database folder.
type Library struct {
	Path    string
	Authors int
	Posts   int
	Files   int
	Size    int64    // bytes on disk; negative while still being counted
	Problem *Problem // why the folder could not be opened; nil when it is open
}

// Problem says why the library folder could not be opened. The server runs on, and the web app offers another folder.
type Problem struct {
	Kind   ProblemKind
	Detail string // the underlying error, shown for ProblemOther
}

// ProblemKind is a known reason a library folder cannot be opened.
type ProblemKind int

const (
	ProblemInvalidDatabase ProblemKind = iota // the file is not a PostPock database
	ProblemNetwork                            // the folder is on a network drive, which SQLite's WAL mode does not support
	ProblemAccess                             // the folder cannot be created, read or written
	ProblemOther
)

// Web is whether the server hosts the web app from the frontend folder or runs as an API only.
type Web struct {
	Served bool
	Reason WebReason // why not, while not served
	Detail string    // the underlying error for WebUnreadable
}

// WebReason is why the web app is not served.
type WebReason int

const (
	WebMissing    WebReason = iota // there is no frontend folder next to the program
	WebNoIndex                     // the folder has no index.html
	WebUnreadable                  // the folder could not be read
)

// Platform is a platform PostPock can connect to.
type Platform struct {
	Name  string
	State Connection
}

// Connection is the state of a platform's connection (section 9.2). A sign-in in progress does not change it.
type Connection int

const (
	NotConnected Connection = iota
	Connected
	Expired
)

// Runtime is what indexing and search run on.
type Runtime struct {
	GPUUnavailable bool     // selected devices or runtime missing; never imply CPU fallback
	Engine         string   // the ONNX Runtime version in dependence/; "" when it is missing or fails to load
	GPU            []string // the graphics cards in use for inference; empty when everything runs on the CPU
	Models         []Model  // the models in memory now, at most one of each kind
}

// Model is an index model in memory.
type Model struct {
	Name     string
	Kind     ModelKind
	Device   string    // "CPU" or the name of the card it runs on
	LastUsed time.Time // it leaves memory five minutes after this
}

// ModelKind is the index a model builds.
type ModelKind int

const (
	TextModel ModelKind = iota
	ImageModel
)

// ModelIdle is how long a model may stay unused before it leaves memory.
const ModelIdle = 5 * time.Minute

// Task is one background task, with the tasks module's own names for its type, stage and error.
type Task struct {
	ID       string
	Type     string // post-list, sync, update-fetch, ingest, import, index, export, model-download, gpu-check, gpu-install, gpu-remove, snapshot-create, snapshot-load, snapshot-export or snapshot-import
	State    TaskState
	Stage    string   // such as connecting, listing, comparing, trial, downloading, waiting
	Platform string   // the platform's name, for tasks about one platform
	Authors  []string // the names of the first few authors it covers
	AuthorN  int      // how many authors it covers in all
	Subject  string   // for tasks not about authors: the model, snapshot or file it works on
	Done     int64
	Total    int64 // 0 while not known
	Unit     Unit
	Queue    int       // its place in its lane while queued, 1 being next
	Resume   time.Time // while the platform limits requests: when it accepts them again
	Started  time.Time
	Finished time.Time
	Result   []Count // what a finished task achieved, such as {saved 12} {skipped 2} {failed 1}
	Error    string  // the error code of a failed task
}

// TaskState is where a task is in its life.
type TaskState int

const (
	Queued TaskState = iota
	Active
	Done
	Failed
	Canceled
)

// Unit is what a task's progress counts.
type Unit int

const (
	Items Unit = iota
	Posts
	Files
	Bytes
	Authors
)

// Count is one figure of a task's result, keyed as the tasks module reports it.
type Count struct {
	Key string // saved, skipped, failed, synced, unsynced, updated, unavailable, ignored, ready, unchanged, hidden, missing, posts, files, bytes, changes, snapshots
	N   int64
}

// LogEntry is one line of the server's log.
type LogEntry struct {
	Seq     uint64 // increases by one with every entry the app logs
	Time    time.Time
	Level   slog.Level
	Module  string
	Message string
	Attrs   []Attr // the entry's other attributes, in order
}

// Attr is one attribute of a log entry, already formatted.
type Attr struct{ Key, Value string }
