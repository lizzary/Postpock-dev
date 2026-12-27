package tui

import (
	"strings"
	"time"
)

// text is everything the terminal writes, in one language. The terminal follows the library's language setting; the
// two languages are in text_en.go and text_zh.go. New task types, stages, result keys and error codes need a name in
// both, or the terminal shows their code.
type text struct {
	placeholder string
	yesNo       string
	pageTitles  [5]string

	phases     [3]string // Starting, Running, Stopping
	startSteps [3]string
	stopSteps  [4]string
	stopAgain  string
	portMoved  func(wanted, port int) string
	since      func(clock string, up time.Duration) string
	connection [3]string // NotConnected, Connected, Expired

	libraryDown, libraryFix string
	problems                [4]string // by ProblemKind; the last is shown when the detail is missing
	apiOnly                 string
	webReasons              [3]string

	library, access, engine, platforms string
	postsBy                            func(posts, authors int) string
	filesSize                          func(files int, size string) string
	counting                           string
	reach, reachAfter                  [2]string // by whether the network is (or will be) let in
	password, mcp                      [2]string
	engineMissing, noModel, inUse      string
	idle                               func(time.Duration) string

	tasks, noTasks, canceled        string
	running, waitingTasks, finished string
	listSep                         string
	taskCounts                      func(running, queued int) string
	moreTasks                       func(n int) string
	types, stages, results, errors  map[string]string
	units                           [5]string // by Unit, after a count: "posts", "篇"
	unitSep                         string
	andMore                         func(names string, shown, total int) string // the first of many authors
	authors                         func(n int) string
	queued                          func(place int) string
	waiting                         func(platform, clock string) string
	left                            func(time.Duration) string
	startedAt                       func(clock string, ago time.Duration) string
	ranFrom                         func(clock string, took time.Duration) string
	ago                             func(at, now time.Time) string // when a task finished, said as Prism says it
	thePlatform                     string                         // stands in for a platform's name when a task has none

	levels     [4]string // debug, info, warn, error
	levelWidth int
	levelFrom  func(levelIndex int) string
	noLog      string
	below      func(n int) string

	addresses, thisComputer, scan, network, noNetwork, passwordTitle string
	networkState, networkAfter, networkHint, passwordState           [2]string
	mcpState, mcpHint                                                [2]string

	keysHome, keysLog, keysScroll, keysAccess string
	commandsTitle, keysTitle                  string
	keys                                      [][2]string
	commandDesc, argDesc, argNames            map[string]string
	unknown                                   func(line string) string
	usage                                     func(name string, args []string) string
	failed                                    func(err string) string
	notYet, opened, noPassword                string
	serverAlready, serverSaved, serverKept    [2]string
	mcpAlready, mcpDone                       [2]string
	askReset, resetDone, askQuit              string
	askQuitTasks                              func(n int) string
}

func textFor(lang string) *text {
	if strings.HasPrefix(lang, "zh") {
		return &zh
	}
	return &en
}

func (t *text) taskType(id string) string {
	if s, ok := t.types[id]; ok {
		return s
	}
	return id
}

func (t *text) stage(id string) string {
	if s, ok := t.stages[id]; ok {
		return s
	}
	return id
}

// progress is how far a running task has got, counted in its unit.
func (t *text) progress(k Task) string {
	if k.Unit == Bytes {
		if k.Total > 0 {
			return sizeText(k.Done) + " / " + sizeText(k.Total)
		}
		return sizeText(k.Done)
	}
	s := number(k.Done)
	if k.Total > 0 {
		s += " / " + number(k.Total)
	}
	if u := t.units[k.Unit]; u != "" {
		s += t.unitSep + u
	}
	return s
}

// result is what a finished task achieved. A key may read differently for one type of task, as "updated" does for
// an update check ("3 with updates") and for a sync ("3 updated").
func (t *text) result(k Task) string {
	var parts []string
	for _, c := range k.Result {
		f, ok := t.results[k.Type+"."+c.Key]
		if !ok {
			f, ok = t.results[c.Key]
		}
		n := number(c.N)
		if c.Key == "bytes" {
			n = sizeText(c.N)
		}
		if !ok {
			parts = append(parts, c.Key+" "+n)
			continue
		}
		parts = append(parts, strings.ReplaceAll(f, "{n}", n))
	}
	return strings.Join(parts, " · ")
}

// failure says why a task failed.
func (t *text) failure(k Task) string {
	s, ok := t.errors[k.Error]
	if !ok {
		return t.failed(k.Error)
	}
	p := k.Platform
	if p == "" {
		p = t.thePlatform
	}
	return strings.ReplaceAll(s, "{platform}", p)
}

// argsText is what a command takes, as the menu and the help page write it: the choices when there are two, the name
// of the argument when there are more (the menu lists them once the command is typed), in brackets when it is optional.
func (t *text) argsText(c command) string {
	if len(c.args) == 0 {
		return ""
	}
	s := strings.Join(c.args, " | ")
	if len(c.args) > 2 {
		s = t.argNames[c.name]
	}
	if !c.need {
		return "[" + s + "]"
	}
	return s
}
