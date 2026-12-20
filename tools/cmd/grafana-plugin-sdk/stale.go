package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/config"
)

// removeStaleGeneratedFiles deletes the generated files that this run did not write, in the
// directories it wrote kind code into: <goGenPath>/<kind or group>/<version> and the same under
// tsGenPath. Earlier versions wrote files that newer ones no longer do, such as *_codec_gen.go and
// types.metadata.gen.ts. Only files named as generated (*_gen.go, *_gen.ts, *.gen.ts) whose header
// says DO NOT EDIT are deleted.
//
// A manifest directory can hold other sources' group manifests, so it is cleaned only when this
// run wrote the plugin's manifest there (plugin_manifest_gen.go): a plugin has one plugin root,
// and its groups' manifests sit beside it. There, a <name>_manifest_gen.go that this run did not
// write is deleted, such as one named after a group or app that the plugin renamed or that an
// earlier version named differently.
func removeStaleGeneratedFiles(files codejen.Files, cfg *config.Config) error {
	written := make(map[string]struct{}, len(files))
	dirs := make(map[string]struct{})
	manifestDirs := make(map[string]struct{})
	for _, f := range files {
		path := filepath.Clean(f.RelativePath)
		written[path] = struct{}{}
		if filepath.Base(path) == "plugin_manifest_gen.go" {
			manifestDirs[filepath.Dir(path)] = struct{}{}
		}
		var root string
		switch {
		case strings.HasSuffix(path, ".go"):
			root = cfg.Codegen.GoGenPath
		case strings.HasSuffix(path, ".ts"):
			root = cfg.Codegen.TsGenPath
		default:
			continue
		}
		if kindCodeDir(root, filepath.Dir(path)) {
			dirs[filepath.Dir(path)] = struct{}{}
		}
	}
	for dir := range dirs {
		if err := removeUnwritten(dir, written, generatedFileName); err != nil {
			return err
		}
	}
	for dir := range manifestDirs {
		if err := removeUnwritten(dir, written, manifestFileName); err != nil {
			return err
		}
	}
	return nil
}

// removeUnwritten deletes the files in dir that match, were not written in this run and have a
// DO NOT EDIT header.
func removeUnwritten(dir string, written map[string]struct{}, match func(name string) bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if _, ok := written[path]; ok || entry.IsDir() || !match(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(path) // #nosec G304 -- path is in a directory the generator writes
		if err != nil {
			return err
		}
		if !hasGeneratedHeader(data) {
			continue
		}
		fmt.Printf(" * Removing %s: the generator no longer writes it\n", path)
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func manifestFileName(name string) bool {
	return strings.HasSuffix(name, "_manifest_gen.go")
}

// kindCodeDir reports whether dir is at least two levels below root, as the package of a kind
// version is (<kind>/<version>), and unlike the manifest's directory.
func kindCodeDir(root, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	return len(strings.Split(rel, string(filepath.Separator))) >= 2
}

func generatedFileName(name string) bool {
	return strings.HasSuffix(name, "_gen.go") || strings.HasSuffix(name, "_gen.ts") || strings.HasSuffix(name, ".gen.ts")
}

// hasGeneratedHeader reports whether the comments at the top of a Go or TypeScript file say
// DO NOT EDIT, in line comments or a block comment.
func hasGeneratedHeader(data []byte) bool {
	inBlock := false
	for line := range bytes.Lines(data) {
		line = bytes.TrimSpace(line)
		if bytes.Contains(line, []byte("DO NOT EDIT")) && (inBlock || bytes.HasPrefix(line, []byte("//")) || bytes.HasPrefix(line, []byte("/*"))) {
			return true
		}
		switch {
		case len(line) == 0, bytes.HasPrefix(line, []byte("//")):
		case bytes.HasPrefix(line, []byte("/*")):
			inBlock = !bytes.Contains(line, []byte("*/"))
		case inBlock:
			if bytes.Contains(line, []byte("*/")) {
				inBlock = false
			}
		default:
			return false
		}
	}
	return false
}
