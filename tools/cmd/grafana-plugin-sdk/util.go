package main

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const mkDirPerms = 0o755

// checkAndMakePath makes a path if it doesn't already exist. If the path already exists but is not a directory,
// it will error.
func checkAndMakePath(path string) error {
	if fi, err := os.Stat(path); err != nil {
		err = os.MkdirAll(path, mkDirPerms)
		if err != nil {
			return err
		}
	} else if !fi.IsDir() {
		// HMM
		return fmt.Errorf("%s is already present and a file", path)
	}
	return nil
}

// writeFile writes a file with the given contents, creating the needed directories in the path if they don't exist
//
//nolint:errcheck,gosec,revive
func writeFile(path string, contents []byte) error {
	if strings.Index(path, "/") > 0 {
		fp := path[:strings.LastIndex(path, "/")]
		if err := checkAndMakePath(fp); err != nil {
			return err
		}
	}
	fmt.Printf(" * Writing file %s\n", path)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(contents)
	return err
}

type gomod struct {
	Module struct {
		Path string `json:"Path"`
	} `json:"Module"`
}

// getGoModule returns the go module name by running `go mod edit --json` in the directory of the go.mod file
// Linter doesn't like "Potential file inclusion via variable", which is actually desired here
//
//nolint:errcheck,gosec
func getGoModule(goModPath string) (string, error) {
	dir := filepath.Dir(goModPath)

	cmd := exec.Command("go", "mod", "edit", "-json")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("unable to run go mod edit --json: %w", err)
	}

	var mod gomod
	if err := json.Unmarshal(out, &mod, jsonv1.DefaultOptionsV1()); err == nil {
		return mod.Module.Path, nil
	}

	return "", errors.New("unable to locate module in go.mod file")
}
