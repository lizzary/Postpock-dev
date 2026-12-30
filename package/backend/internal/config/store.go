package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"postpock/internal/host"
)

type Store struct {
	mu    sync.RWMutex
	path  string
	value Config
	lines map[string]int
}

func Open(programDir string) (*Store, error) {
	s := &Store{path: filepath.Join(programDir, "config.toml"), value: defaults()}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		if err := s.save(s.value); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&s.value); err != nil {
		// Decoder diagnostics may quote the current or an adjacent secret.
		var unknown *toml.StrictMissingError
		if errors.As(err, &unknown) {
			first := unknown.Errors[0]
			line, _ := first.Position()
			return nil, fmt.Errorf("%s line %d: unknown key %q", s.path, line, strings.Join(first.Key(), "."))
		}
		var field *toml.DecodeError
		if errors.As(err, &field) {
			line, column := field.Position()
			if key := field.Key(); len(key) > 0 {
				return nil, fmt.Errorf("%s line %d: invalid value for %q", s.path, line, strings.Join(key, "."))
			}
			return nil, fmt.Errorf("%s line %d column %d: invalid TOML syntax or value type", s.path, line, column)
		}
		return nil, fmt.Errorf("%s: invalid TOML", s.path)
	}
	s.lines = fieldLines(data)
	// The decoder matches fields case-insensitively, but TOML keys are case-sensitive.
	for key, line := range s.lines {
		if key != strings.ToLower(key) {
			return nil, fmt.Errorf("%s line %d: unknown key %q", s.path, line, key)
		}
	}
	if key, err := s.value.validate(); err != nil {
		return nil, s.FieldError(key, err)
	}
	return s, nil
}

func (s *Store) Snapshot() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.value.clone()
}

func (c Config) clone() Config {
	c.Database.Attachments = slices.Clone(c.Database.Attachments)
	return c
}

// Update serializes read-modify-write operations. A failed edit never becomes visible.
func (s *Store) Update(edit func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.value.clone()
	if err := edit(&next); err != nil {
		return err
	}
	if reflect.DeepEqual(next, s.value) {
		return nil
	}
	if key, err := next.validate(); err != nil {
		return fmt.Errorf("config %s: %w", key, err)
	}
	return s.save(next)
}

func (s *Store) save(c Config) error {
	data, err := toml.Marshal(c)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := host.ReplaceFile(s.path, data); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	s.value, s.lines = c.clone(), fieldLines(data)
	return nil
}

// FieldError locates a setting rejected at startup by its owning module.
func (s *Store) FieldError(key string, err error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fmt.Errorf("%s line %d (%s): %w", s.path, s.lines[key], key, err)
}

// fieldLines indexes already decoded TOML, including dotted keys and inline tables.
func fieldLines(data []byte) map[string]int {
	lines := make(map[string]int)
	var p unstable.Parser
	p.Reset(data)
	var index func(prefix string, n *unstable.Node) string
	index = func(prefix string, n *unstable.Node) string {
		it := n.Key()
		for it.Next() {
			prefix += string(it.Node().Data) + "."
			lines[strings.TrimSuffix(prefix, ".")] = p.Shape(it.Node().Raw).Start.Line
		}
		if n.Kind == unstable.KeyValue && n.Value().Kind == unstable.InlineTable {
			children := n.Value().Children()
			for children.Next() {
				index(prefix, children.Node())
			}
		}
		return prefix
	}
	var table string
	for p.NextExpression() {
		n := p.Expression()
		if n.Kind == unstable.Table {
			table = index("", n)
		} else {
			index(table, n)
		}
	}
	return lines
}
