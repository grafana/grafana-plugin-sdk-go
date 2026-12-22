// Package missing names WebServices but imports a package that does not exist yet, as a
// package does before its generated code is first written.
package missing

import (
	"github.com/emicklei/go-restful/v3"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/restfulgen/testdata/generated/v1"
)

// WebServices returns no services.
func WebServices() []*restful.WebService {
	_ = v1.Spec{}
	return nil
}
