package devserver

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

// DefaultRequestsDir is where a plugin keeps its request files, relative to the plugin's
// directory. The go tool ignores testdata directories, and tests can read them.
const DefaultRequestsDir = "testdata/requests"

// A requests directory has one subdirectory for each kind of request, holding one JSON file for
// each request. A file holds what the UI's editor for that kind holds: the "request" of the
// endpoint, or access token claims for token. Its JSON string values can be templates (see
// templateStart). For example:
//
//	testdata/requests/
//	  token/viewer.json        access token claims
//	  health/default.json      POST /api/health
//	  query/slow.json          POST /api/query
//	  route/default.json       POST /api/route
//	  admission/create.json    POST /api/admission
//	  conversion/to-v1.json    POST /api/conversion
var requestKinds = []string{"token", "health", "query", "route", "admission", "conversion"}

// filesResponse is the body of GET /api/files.
type filesResponse struct {
	// Dir is the requests directory, as an absolute path. It is empty if there is none.
	Dir string `json:"dir"`
	// Exists is whether Dir exists.
	Exists bool `json:"exists"`
	// Files are the request files, by kind, sorted by name.
	Files map[string][]requestFile `json:"files"`
}

// requestFile is one request file.
type requestFile struct {
	// Name is the file's name without .json.
	Name string `json:"name"`
	// Path is the file's path in the requests directory.
	Path string `json:"path"`
	// Content is the file's text, with its templates as written.
	Content string `json:"content"`
	// Error says why the file is not a request of its kind.
	Error string `json:"error,omitempty"`
}

// maxRequestFileSize bounds a request file. They are hand-written requests.
const maxRequestFileSize = 1 << 20

func (s *Server) handleFiles(w http.ResponseWriter, _ *http.Request) {
	resp, err := readRequestFiles(s.requestsDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// readRequestFiles reads the request files in dir. It reads them on each call, so edits show
// without a restart.
func readRequestFiles(dir string) (filesResponse, error) {
	resp := filesResponse{Dir: dir, Files: make(map[string][]requestFile, len(requestKinds))}
	for _, kind := range requestKinds {
		resp.Files[kind] = []requestFile{}
	}
	if dir == "" {
		return resp, nil
	}
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return resp, nil
	}
	if err != nil {
		return resp, err
	}
	if !info.IsDir() {
		return resp, errors.New(dir + " is not a directory")
	}
	resp.Exists = true
	for _, kind := range requestKinds {
		entries, err := os.ReadDir(filepath.Join(dir, kind))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return resp, err
		}
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), ".json")
			if !ok || name == "" || !e.Type().IsRegular() {
				continue
			}
			resp.Files[kind] = append(resp.Files[kind], readRequestFile(dir, kind, e.Name(), name))
		}
		slices.SortFunc(resp.Files[kind], func(a, b requestFile) int { return strings.Compare(a.Name, b.Name) })
	}
	return resp, nil
}

func readRequestFile(dir, kind, fileName, name string) requestFile {
	f := requestFile{Name: name, Path: kind + "/" + fileName}
	info, err := os.Stat(filepath.Join(dir, kind, fileName))
	if err == nil && info.Size() > maxRequestFileSize {
		f.Error = "the file is larger than 1 MiB"
		return f
	}
	content, err := os.ReadFile(filepath.Join(dir, kind, fileName)) //nolint:gosec // a file in the user's own requests directory
	if err != nil {
		f.Error = err.Error()
		return f
	}
	f.Content = string(content)
	if err := checkRequest(kind, content); err != nil {
		f.Error = err.Error()
	}
	return f
}

// checkRequest reports whether content is a request of kind, as the endpoint would read it,
// without rendering its templates or sending it.
func checkRequest(kind string, content []byte) error {
	raw := jsontext.Value(content)
	if !raw.IsValid() {
		var v any
		if err := json.Unmarshal(content, &v); err != nil {
			return err
		}
		return errors.New("not valid JSON")
	}
	if raw.Kind() != '{' {
		return errors.New("a request file holds a JSON object")
	}
	strict := json.RejectUnknownMembers(true)
	switch kind {
	case "health":
		return protojson.Unmarshal(content, &pluginv3.CheckHealthRequest{})
	case "query":
		return json.Unmarshal(content, &queryRequest{}, strict)
	case "route":
		return json.Unmarshal(content, &routeRequest{}, strict)
	case "admission":
		return json.Unmarshal(content, &admissionRequest{}, strict)
	case "conversion":
		return json.Unmarshal(content, &conversionRequest{}, strict)
	}
	return nil
}
