// Copyright 2026 Maruf Yunus
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Saved is what came of an attempt to save a test.
type Saved struct {
	Test    *Test
	File    string
	Written bool
	Proof   *Proof
	Drafted []string
	Diff    *Diff // against the version it replaces
	Exists  bool
}

// SaveOptions say what may happen to a test that is there already.
type SaveOptions struct{ Replace, Weaker bool }

// Save records a test, proves it, and writes it only if it can be trusted.
func (c *Config) Save(ctx context.Context, t *Test, o SaveOptions) (*Saved, error) {
	slug := Slug(t.Name)
	if slug == "" {
		return nil, errors.New("the test needs a name, such as \"create a user\"")
	}
	s := &Saved{Test: t, File: filepath.ToSlash(filepath.Join(c.Folder, slug+".json"))}
	_, err := os.Stat(c.path(slug))
	s.Exists = err == nil
	if s.Exists && !o.Replace {
		return s, fmt.Errorf("%s is there already. Use another name, or replace it", s.File)
	}
	full, rec, drafted, err := c.Record(ctx, t)
	if err != nil {
		return s, err
	}
	s.Test, s.Drafted = full, drafted
	if s.Proof, err = full.Prove(rec); err != nil {
		return s, err
	}
	if !s.Proof.Good() {
		return s, nil
	}
	if s.Exists {
		old, err1 := c.Open(slug)
		was, err2 := c.Answers(slug)
		if err1 == nil && err2 == nil {
			if d, err := Compare(old, was, full, rec); err == nil {
				s.Diff = d
				if len(d.Weaker) > 0 && !o.Weaker {
					return s, nil
				}
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(c.answer(slug)), 0o755); err != nil {
		return s, err
	}
	if err := write(c.answer(slug), Pretty(rec)); err != nil {
		return s, err
	}
	if err := write(c.path(slug), Pretty(full)); err != nil {
		return s, err
	}
	s.Written = true
	return s, nil
}

func write(file, text string) error {
	if err := os.WriteFile(file+".new", []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}
