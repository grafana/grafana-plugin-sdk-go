package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/grafana/codejen"
)

// hasManifestGoFile reports whether dir holds a generated Go app manifest, under its current
// name (<group>_manifest_gen.go) or its old one (<group>_manifest.go).
func hasManifestGoFile(dir string) bool {
	for _, pattern := range []string{"*_manifest_gen.go", "*_manifest.go"} {
		if m, _ := filepath.Glob(filepath.Join(dir, pattern)); len(m) > 0 {
			return true
		}
	}
	return false
}

// legacyGoFileName returns the name a generated Go file had before every generated Go file got
// the _gen.go suffix, or "" if the file kept its name.
func legacyGoFileName(name string) string {
	switch {
	case name == "constants_gen.go":
		return "constants.go"
	case strings.HasSuffix(name, "_manifest_gen.go"):
		return strings.TrimSuffix(name, "_gen.go") + ".go"
	}
	return ""
}

// removeLegacyGeneratedFiles deletes the files that earlier versions generated under the old
// names (constants.go and <group>_manifest.go) next to the files that replace them, so the
// package does not declare everything twice. A file is deleted only if its leading comment says
// DO NOT EDIT or its content matches the new file. Any other file is kept, with a warning.
func removeLegacyGeneratedFiles(files codejen.Files) error {
	for _, f := range files {
		legacy := legacyGoFileName(filepath.Base(f.RelativePath))
		if legacy == "" {
			continue
		}
		path := filepath.Join(filepath.Dir(f.RelativePath), legacy)
		old, err := os.ReadFile(path) // #nosec G304 -- path is derived from a generated file path
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !bytes.Equal(old, f.Data) && !hasDoNotEditHeader(old) {
			fmt.Printf(" ! Keeping %s: it does not look generated. Delete it if it duplicates %s\n", path, f.RelativePath)
			continue
		}
		fmt.Printf(" * Removing old generated file %s\n", path)
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

// hasDoNotEditHeader reports whether the comment lines at the top of a Go file say DO NOT EDIT.
func hasDoNotEditHeader(data []byte) bool {
	for line := range bytes.Lines(data) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("//")) {
			return false
		}
		if bytes.Contains(line, []byte("DO NOT EDIT")) {
			return true
		}
	}
	return false
}
