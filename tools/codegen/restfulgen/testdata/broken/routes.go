// Package broken names WebServices but does not build, as a package does when it uses
// generated code that has not been regenerated.
package broken

import "github.com/emicklei/go-restful/v3"

// WebServices returns no services.
func WebServices() []*restful.WebService {
	return notGeneratedYet()
}
