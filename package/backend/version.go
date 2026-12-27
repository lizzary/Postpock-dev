// Package postpock provides the project version shared by all entry points.
package postpock

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var version string

func Version() string { return strings.TrimSpace(version) }
