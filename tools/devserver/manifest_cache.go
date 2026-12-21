package devserver

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/grafana/grafana-plugin-sdk-go/v3/admission"
	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest/manifestio"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
)

type manifestCache struct {
	mu      sync.Mutex
	current *loadedManifest
	err     error
}

// A request keeps one immutable revision even if the next request reloads the file.
type loadedManifest struct {
	sdkmanifest.PluginManifest
	raw      []byte
	problems []manifestProblemView
	warnings []string
	groups   map[string]*loadedGroup
}

type loadedGroup struct {
	sdkmanifest.GroupDefinition
	converter     *conversion.Converter
	conversionErr error
	reviewer      *admission.Reviewer
	admissionErr  error
}

// Compare contents so an editor can replace the file without changing its size or timestamp.
// Only loading is serialized. Calls to the compiled hooks run outside the lock.
func (s *Server) readManifest() (*loadedManifest, error) {
	if s.manifestFile == "" {
		return nil, nil
	}
	cache := &s.manifest
	cache.mu.Lock()
	defer cache.mu.Unlock()
	raw, err := os.ReadFile(s.manifestFile) // #nosec G304 -- the CLI selects the local manifest.
	if errors.Is(err, os.ErrNotExist) {
		cache.current, cache.err = nil, nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if cache.current == nil || !bytes.Equal(cache.current.raw, raw) {
		cache.current = &loadedManifest{raw: raw}
		cache.err = s.loadManifest(cache.current)
	}
	if cache.err != nil {
		return nil, cache.err
	}
	return cache.current, nil
}

func (s *Server) loadManifest(m *loadedManifest) error {
	manifest, err := manifestio.Read(bytes.NewReader(m.raw), manifestio.WithPartialRoutes(func(p manifestio.RouteProblem) {
		m.problems = append(m.problems, manifestProblemView{Group: p.Group, Version: p.Version, Path: p.Path, Method: p.Method, Reason: p.Reason})
	}))
	if err != nil {
		return err
	}
	m.PluginManifest = manifest
	m.groups = make(map[string]*loadedGroup, len(m.APIs))
	for _, api := range m.APIs {
		g := s.compileGroup(api)
		m.groups[api.Group] = g
		// The runtime compilers stop at the first failure. Collect precise paths for
		// every bad script only on failure, keeping the other phase available.
		if g.conversionErr != nil || g.admissionErr != nil {
			for _, name := range slices.Sorted(maps.Keys(api.Kinds)) {
				for _, problem := range manifestcheck.Scripts(api.Kinds[name].Hooks) {
					m.warnings = append(m.warnings, fmt.Sprintf("group %q kind %q %v", api.Group, name, problem))
				}
			}
		}
	}
	return nil
}

func (s *Server) compileGroup(api sdkmanifest.GroupDefinition) *loadedGroup {
	g := &loadedGroup{GroupDefinition: api}
	g.converter, g.conversionErr = conversion.New(api, conversionBackend{s.conversion})
	g.reviewer, g.admissionErr = admission.New(api, admissionBackend{s.admission})
	return g
}

func (s *Server) readGroup(name string) (*loadedGroup, error) {
	m, err := s.readManifest()
	if err != nil || m == nil {
		return nil, err
	}
	return m.groups[name], nil
}
