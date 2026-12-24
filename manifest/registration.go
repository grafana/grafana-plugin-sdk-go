package manifest

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
)

// reservedKinds are the kind names that Grafana's API server registers in every group version
// of a plugin's API, or looks up by name alone: Kubernetes' watch event, options and unversioned
// types, and Grafana's options for custom routes. The two that end in List are the list types
// of two others.
var reservedKinds = map[string]bool{
	"WatchEvent": true, "ListOptions": true, "GetOptions": true, "DeleteOptions": true,
	"CreateOptions": true, "UpdateOptions": true, "PatchOptions": true,
	"Status": true, "APIVersions": true, "APIGroupList": true, "APIGroup": true, "APIResourceList": true,
	"PartialObjectMetadata": true, "PartialObjectMetadataList": true,
	"ResourceCallOptions": true,
}

// CheckRegistration reports what Grafana's API server cannot register in the group, which
// Validate does not check:
//   - a kind named after a type that Grafana registers in every group, such as Status,
//     WatchEvent or ListOptions;
//   - a kind named after another kind's list type, <Kind>List, in any version: Grafana
//     registers every kind of a group in one internal version too;
//   - the app resource outside the group named by the plugin ID: app is the plugin's Settings,
//     which an external group or a .datasource.grafana.app group cannot declare.
//
// It returns every problem it finds, joined.
func (m *GroupDefinition) CheckRegistration() error {
	names := map[string]bool{}
	for _, v := range m.Versions {
		for _, name := range m.KindNamesForVersion(v.Name) {
			names[name] = true
		}
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if reservedKinds[name] {
			errs = append(errs, fmt.Errorf("kind %s: Grafana's API server registers a type named %s in every group", name, name))
		}
		if list := name + "List"; names[list] {
			errs = append(errs, fmt.Errorf("kind %s: its list type %s is also a kind", name, list))
		}
		if m.Kinds[name].Resource == "app" && (manifestutil.ExternalGroup(m.Group) || strings.HasSuffix(m.Group, ".datasource.grafana.app")) {
			errs = append(errs, fmt.Errorf("kind %s: resource app is the plugin's Settings, in the group named by the plugin ID, not in group %s", name, m.Group))
		}
	}
	return errors.Join(errs...)
}
