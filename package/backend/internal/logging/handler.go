package logging

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
)

type handler struct {
	log     *Log
	minimum slog.Level
	prefix  string
	attrs   []slog.Attr
}

func (h handler) Enabled(_ context.Context, level slog.Level) bool { return level >= h.minimum }

func (h handler) WithGroup(name string) slog.Handler {
	if name != "" {
		h.prefix += name + "."
	}
	return h
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.attrs = slices.Clone(h.attrs)
	for _, a := range attrs {
		h.attrs = appendClean(h.attrs, h.prefix, a)
	}
	return h
}

func (h handler) Handle(ctx context.Context, r slog.Record) error {
	attrs := slices.Clip(h.attrs)
	r.Attrs(func(a slog.Attr) bool {
		attrs = appendClean(attrs, h.prefix, a)
		return true
	})
	e := Entry{Time: r.Time, Level: r.Level, Module: "app", Message: cleanText(r.Message)}
	record := slog.NewRecord(e.Time, e.Level, e.Message, r.PC)
	for _, a := range attrs {
		if a.Key == "module" {
			e.Module = a.Value.String()
			continue
		}
		e.Attrs = append(e.Attrs, Attr{Key: a.Key, Value: a.Value.String()})
		record.AddAttrs(a)
	}
	record.AddAttrs(slog.String("module", e.Module))
	return h.log.write(ctx, record, e)
}

const redacted = "[redacted]"
const sensitiveName = `cookie|authorization|password|passwd|token|secret|signature|session|storage[._-]?state|credential|(?:api|mcp)[._-]?key|query|search`

var (
	privateKey = regexp.MustCompile(`(?i)` + sensitiveName + `|(?:^|\.)(?:auth|headers?|body|pwd|q)(?:\.|$)`)
	// Network errors can contain a URL or a whole serialized header. Strip
	// URL credentials, fragments and queries, including unknown signing keys.
	privateURL  = regexp.MustCompile(`(?i)(?:https?://|/)[^\s"'<>]*[?#@][^\s"'<>]*`)
	privateText = regexp.MustCompile(`(?is)(?:\b(?:bearer|basic)\s+|(?:(?:` + sensitiveName + `)[\w.-]*|\b(?:auth|pwd|q))["']?\s*[:=]).*`)
)

func cleanText(text string) string {
	text = privateURL.ReplaceAllString(text, redacted)
	return privateText.ReplaceAllString(text, redacted)
}

// Resolve and flatten before fan-out so that With, groups and inline
// attributes are filtered identically in every destination.
func appendClean(dst []slog.Attr, prefix string, a slog.Attr) []slog.Attr {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return dst
	}
	key := prefix + a.Key
	if privateKey.MatchString(key) {
		return append(dst, slog.String(key, redacted))
	}
	switch a.Value.Kind() {
	case slog.KindGroup:
		if a.Key != "" {
			prefix = key + "."
		}
		for _, child := range a.Value.Group() {
			dst = appendClean(dst, prefix, child)
		}
		return dst
	case slog.KindString:
		a.Value = slog.StringValue(cleanText(a.Value.String()))
	case slog.KindAny:
		// Never dump arbitrary objects (request bodies, maps, header lists,
		// browser state). Callers should log their useful scalar fields.
		switch v := a.Value.Any().(type) {
		case error:
			a.Value = slog.StringValue(cleanText(v.Error()))
		case nil:
		default:
			a.Value = slog.StringValue(redacted)
		}
	}
	a.Key = strings.ReplaceAll(key, "\n", " ")
	return append(dst, a)
}
