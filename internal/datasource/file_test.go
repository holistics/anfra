package datasource

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/repo"
)

// repoWith is a repo whose data_sources.yml is yml, and whose .env is dotEnv
// unless that is empty.
func repoWith(t *testing.T, yml, dotEnv string) repo.Local {
	t.Helper()
	root := t.TempDir()
	configDir := filepath.Join(root, ".anfra")
	if err := os.Mkdir(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, FileName), []byte(yml), 0o600); err != nil {
		t.Fatal(err)
	}
	if dotEnv != "" {
		if err := os.WriteFile(filepath.Join(root, repo.DotEnvName), []byte(dotEnv), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return repo.Local{Dir: root, ConfigDir: configDir}
}

func loadDataSource(t *testing.T, local repo.Local, name string) DataSource {
	t.Helper()
	f, err := Load(local)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := f.DataSource(name)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// References become their variables' values as text, among other text or
// alone; a default stands in for a variable unset or empty; $${ is a literal
// ${, and a lone $ is itself. Keys are never read for references.
func TestReferencesAsText(t *testing.T) {
	t.Setenv("ANFRA_TEST_USER", "anfra")
	t.Setenv("ANFRA_TEST_PASSWORD", "12345")
	t.Setenv("ANFRA_TEST_EMPTY", "")
	dir := repoWith(t, `data_sources:
  w:
    type: postgresql
    connection:
      user: ${ANFRA_TEST_USER}
      password: ${ANFRA_TEST_PASSWORD}
      url: postgres://${ANFRA_TEST_USER}:${ANFRA_TEST_PASSWORD}@db/shop
      host: ${ANFRA_TEST_UNSET:-localhost}
      schema: ${ANFRA_TEST_EMPTY:-public}
      empty: ${ANFRA_TEST_EMPTY}
      none: ${ANFRA_TEST_UNSET:-}
      literal: p$$${ANFRA_TEST_USER}$word
      ${ANFRA_TEST_USER}: key
`, "")
	got := loadDataSource(t, dir, "w").Connection
	want := map[string]any{ //nolint:gosec // G101: fake credentials
		"user":               "anfra",
		"password":           "12345", // text, not a number
		"url":                "postgres://anfra:12345@db/shop",
		"host":               "localhost",
		"schema":             "public",
		"empty":              "",
		"none":               "",
		"literal":            "p$${ANFRA_TEST_USER}$word",
		"${ANFRA_TEST_USER}": "key",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("connection =\n%#v\nwant\n%#v", got, want)
	}
}

// |fromjson reads a variable's value as JSON, in place of the whole value: an
// object becomes a mapping, a number a number (its exact text), a default too.
func TestReferencesFromJSON(t *testing.T) {
	t.Setenv("ANFRA_TEST_CONN", `{"host": "db", "port": 5432, "ssl": true, "big": 12345678901234567890}`)
	t.Setenv("ANFRA_TEST_PORT", "6543")
	t.Setenv("ANFRA_TEST_HOST", `"replica"`)
	dir := repoWith(t, `data_sources:
  whole:
    type: postgresql
    connection: ${ANFRA_TEST_CONN|fromjson}
  keys:
    type: postgresql
    connection:
      host: ${ANFRA_TEST_HOST|fromjson}
      port: ${ANFRA_TEST_PORT|fromjson}
      timeout: ${ANFRA_TEST_UNSET:-30|fromjson}
`, "")
	whole := loadDataSource(t, dir, "whole").Connection
	if whole["host"] != "db" || whole["port"] != 5432 || whole["ssl"] != true || len(whole) != 4 {
		t.Errorf("whole connection = %#v", whole)
	}
	if big := whole["big"]; big == nil || big == 0 {
		t.Errorf("big = %#v", big)
	}
	keys := loadDataSource(t, dir, "keys").Connection
	if keys["host"] != "replica" || keys["port"] != 6543 || keys["timeout"] != 30 {
		t.Errorf("keys connection = %#v", keys)
	}
}

// A variable that isn't set fails only the data source using it, naming every
// such variable of it; compiling, which needs only types, is unaffected.
func TestReferencesUnset(t *testing.T) {
	t.Setenv("ANFRA_TEST_HOST", "db")
	dir := repoWith(t, `data_sources:
  dev:
    type: postgresql
    connection:
      host: ${ANFRA_TEST_HOST}
  prod:
    type: postgresql
    connection:
      host: ${ANFRA_TEST_PROD_HOST}
      password: ${ANFRA_TEST_PROD_PASSWORD|fromjson}
      user: ${ANFRA_TEST_PROD_HOST}
`, "")
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Dialects(context.Background()); err != nil {
		t.Errorf("dialects: %v", err)
	}
	if _, err := f.DataSource("dev"); err != nil {
		t.Errorf("dev: %v", err)
	}
	_, err = f.Connection(context.Background(), "prod", DataPermModeGoverned)
	if err == nil || !strings.Contains(err.Error(), `data source "prod"`) ||
		!strings.Contains(err.Error(), "uses ANFRA_TEST_PROD_HOST and ANFRA_TEST_PROD_PASSWORD, which aren't set") {
		t.Errorf("prod: %v", err)
	}
}

// A type that refers to a variable that isn't set fails compiling.
func TestReferencesUnsetType(t *testing.T) {
	dir := repoWith(t, "data_sources:\n  w:\n    type: ${ANFRA_TEST_TYPE}\n", "")
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Dialects(context.Background()); err == nil || !strings.Contains(err.Error(), "uses ANFRA_TEST_TYPE, which isn't set") {
		t.Errorf("dialects: %v", err)
	}
	t.Setenv("ANFRA_TEST_TYPE", "mysql")
	d, err := f.Dialects(context.Background())
	if err != nil || len(d) != 1 || d[0].DBType != "mysql" {
		t.Errorf("dialects = %v, %v", d, err)
	}
}

// .env at the repo's root gives a variable the environment doesn't set; the
// environment wins. Single quotes keep a $ as it is.
func TestReferencesDotEnv(t *testing.T) {
	t.Setenv("ANFRA_TEST_HOST", "from-env")
	dir := repoWith(t, `data_sources:
  w:
    type: postgresql
    connection:
      host: ${ANFRA_TEST_HOST}
      password: ${ANFRA_TEST_PASSWORD}
`, "ANFRA_TEST_HOST=from-file\nANFRA_TEST_PASSWORD='p@ss$word'\n")
	got := loadDataSource(t, dir, "w").Connection
	if got["host"] != "from-env" || got["password"] != "p@ss$word" {
		t.Errorf("connection = %#v", got)
	}
}

// .env is read only for a variable the environment doesn't set, so one anfra
// can't parse fails only what needs it, without quoting its text.
func TestReferencesDotEnvUnreadable(t *testing.T) {
	t.Setenv("ANFRA_TEST_HOST", "db")
	dir := repoWith(t, `data_sources:
  set:
    type: postgresql
    connection:
      host: ${ANFRA_TEST_HOST}
  unset:
    type: postgresql
    connection:
      host: ${ANFRA_TEST_OTHER}
`, "SECRET='hunter2\n")
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.DataSource("set"); err != nil {
		t.Errorf("set: %v", err)
	}
	_, err = f.DataSource("unset")
	if err == nil || !strings.Contains(err.Error(), "can't read") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("unset: %v", err)
	}
}

// A reference written wrong fails loading, naming the data source and key.
func TestReferencesWrittenWrong(t *testing.T) {
	for value, want := range map[string]string{
		"${ANFRA_TEST_HOST":              "connection.host has a ${ with no closing }",
		"${ANFRA_TEST_HOST|json}":        "there is no |json filter",
		"db-${ANFRA_TEST_HOST|fromjson}": "inside other text",
		"${1HOST}":                       "doesn't start with a variable's name",
		"${ANFRA_TEST_HOST:-${OTHER}}":   "a default can't do",
		"${ANFRA_TEST_HOST-db}":          "isn't a reference anfra can read",
	} {
		dir := repoWith(t, "data_sources:\n  w:\n    type: postgresql\n    connection:\n      host: '"+value+"'\n", "")
		_, err := Load(dir)
		if err == nil || !strings.Contains(err.Error(), `data source "w"`) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", value, err)
		}
	}
}

// |fromjson on a value that isn't JSON says where, never what.
func TestReferencesNotJSON(t *testing.T) {
	for value, want := range map[string]string{ //nolint:gosec // G101: fake credentials
		`{"password": hunter2}`:  "isn't valid JSON (at character",
		`{"password": "hunter2"`: "isn't valid JSON (it ends early)",
		`"hunter2" "hunter2"`:    "has more after its JSON value",
		``:                       "isn't valid JSON (it's empty)",
	} {
		t.Setenv("ANFRA_TEST_CONN", value)
		dir := repoWith(t, "data_sources:\n  w:\n    type: postgresql\n    connection: ${ANFRA_TEST_CONN|fromjson}\n", "")
		f, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.DataSource("w")
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", value, err)
		}
	}
}

// An alias reads its anchor's values resolved.
func TestReferencesThroughAlias(t *testing.T) {
	t.Setenv("ANFRA_TEST_HOST", "db")
	dir := repoWith(t, `data_sources:
  a:
    type: postgresql
    connection: &conn
      host: ${ANFRA_TEST_HOST}
  b:
    type: postgresql
    connection: *conn
`, "")
	if got := loadDataSource(t, dir, "b").Connection["host"]; got != "db" {
		t.Errorf("host = %#v", got)
	}
}

// The identity hashes the resolved connection: another value of a variable is
// another identity.
func TestReferencesIdentity(t *testing.T) {
	dir := repoWith(t, "data_sources:\n  w:\n    type: postgresql\n    connection:\n      password: ${ANFRA_TEST_PASSWORD}\n", "")
	t.Setenv("ANFRA_TEST_PASSWORD", "one")
	first := loadDataSource(t, dir, "w").Identity
	t.Setenv("ANFRA_TEST_PASSWORD", "two")
	if loadDataSource(t, dir, "w").Identity == first {
		t.Error("another password is the same identity")
	}
}
