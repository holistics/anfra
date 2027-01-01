package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The engine package, and the shared packages hosts build on (shared/: apperr,
// appstep, apptracing, apikit, httpkit, requestid, repoconfig, ...), are meant to be the ONLY
// importable packages outside internal/. That is
// the property the repo split rests on: everything else can be refactored
// freely because no other module can reach it.
//
// The shared packages are public because a host shares them: an engine error
// reaches it as a formal error, with typed details and the engine's steps,
// rendered by the host's own renderer; and the engine's operations are served by
// the same API framework (apikit, over httpkit and requestid) in `anfra serve`
// and in a host. They are grouped under shared/ so they can move to a module of
// their own.
//
// It is also the property that erodes silently. Adding a package at the top
// level is a one-line mistake that nothing else would catch — the build stays
// green, the tests pass, and an open-source API has quietly grown a second
// entry point that someone will import and then depend on.
//
// Listing what is allowed rather than what is forbidden is deliberate: a new
// top-level package fails this test by default.
func TestOnlyTheAPIPackagesAreExported(t *testing.T) {
	allowed := map[string]bool{
		"engine": true,
		// The query cache store's conformance suite, which a platform's own store
		// must pass (docs/designs/query-cache.md#the-store). Its types are
		// engine's aliases.
		"engine/querycache":     true,
		"engine/querycachetest": true,
		"shared/apperr":         true,
		"shared/appstep":        true,
		"shared/apptracing":     true,
		"shared/apikit":         true,
		"shared/httpkit":        true,
		"shared/jsonkit":        true,
		"shared/requestid":      true,
		// What a log record names: the events shared/'s packages log, and a
		// platform defines its own beside (docs/designs/logs.md).
		"shared/logkit": true,
		// What a repo is, for anything handling one outside the engine (anfra-cloud,
		// receiving a publish): which files make it up, and how content is named.
		"shared/repoformat": true,
		// A repo's settings, .anfra/config.yml: what each setting is (its schema),
		// reading the file, and laying overrides over it, for a platform applying
		// a published repo's settings as the CLI does (anfra-cloud's
		// docs/designs/repos/config.md). The file's format is public with it.
		"shared/repoconfig": true,
		// How a server runs its background routines, anfra's and an embedding
		// platform's alike (docs/designs/background-routines.md).
		"shared/routine": true,
		// The caller named on every span and log record, which a platform embedding
		// the engine installs on its own tracer provider and logger, as anfra-cloud
		// will in place of its own (docs/designs/observability.md).
		"shared/telemetry": true,
		// Where an installed app came from, in its anfra-template block: for a
		// platform that installs app templates or reads what installed them.
		"shared/templates": true,
		// Data Apps in a chat app, which anfra-cloud serves from its own MCP server.
		"shared/mcpapp": true,
		// The three-way merge of a repo's files, and of one file's text.
		"shared/textmerge": true,
		"shared/treemerge": true,
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve module root: %v", err)
	}

	var exported []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		base := d.Name()
		// Skip the module root itself, and trees that cannot contribute an
		// importable library package.
		if rel == "." {
			return nil
		}
		if base == "internal" || base == "testdata" || base == "node_modules" ||
			strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") {
			return filepath.SkipDir
		}
		// cmd/ holds package main, which no one can import.
		if rel == "cmd" || strings.HasPrefix(rel, "cmd"+string(filepath.Separator)) {
			return filepath.SkipDir
		}
		if hasGoLibrary(t, path) {
			exported = append(exported, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	for _, pkg := range exported {
		if !allowed[pkg] {
			t.Errorf("package %q is importable from outside this module; "+
				"only engine, engine/querycache, engine/querycachetest and shared/{apperr,appstep,apptracing,apikit,httpkit,jsonkit,logkit,mcpapp,repoconfig,repoformat,requestid,routine,telemetry,templates,textmerge,treemerge} are meant to be. Move it under internal/, "+
				"or add it here deliberately and accept that it is public API forever.", pkg)
		}
	}
	if len(exported) == 0 {
		t.Error("found no exported packages at all — this test is not looking where it thinks it is")
	}
}

// hasGoLibrary reports whether dir holds a non-main, non-test Go package.
func hasGoLibrary(t *testing.T, dir string) bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "package ") {
				return strings.TrimSpace(strings.TrimPrefix(line, "package ")) != "main"
			}
		}
	}
	return false
}
