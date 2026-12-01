package datasource

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"github.com/joho/godotenv"
)

// variables is where a reference's variable is looked up: the process's
// environment, then the repo's .env. .env is read once, and only when a
// variable the environment doesn't set is asked for.
type variables struct {
	dotEnvPath string

	once   sync.Once
	dotEnv map[string]string
	err    error
}

// lookUp is the variable's value, and whether it is set. An error is .env
// that can't be read.
func (v *variables) lookUp(name string) (string, bool, error) {
	if value, ok := os.LookupEnv(name); ok {
		return value, true, nil
	}
	v.once.Do(v.readDotEnv)
	if v.err != nil {
		return "", false, v.err
	}
	value, ok := v.dotEnv[name]
	return value, ok, nil
}

func (v *variables) readDotEnv() {
	m, err := godotenv.Read(v.dotEnvPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return
	case err != nil:
		// godotenv's error quotes the file's text, which may hold secrets.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			v.err = fmt.Errorf("read %s: %w", v.dotEnvPath, pathErr.Err)
			return
		}
		v.err = fmt.Errorf("can't read %s: a line in it isn't NAME=value, or has a quote that isn't closed", v.dotEnvPath)
		return
	}
	v.dotEnv = m
}
