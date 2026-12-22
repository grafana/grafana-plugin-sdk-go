package v1alpha1

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"

	kversion "k8s.io/apimachinery/pkg/version"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/manifestutil"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// ToGroupDefinition converts one inline API to the runtime model.
func (s *PluginManifestGroupDefinition) ToGroupDefinition() (sdkmanifest.GroupDefinition, error) {
	data := sdkmanifest.GroupDefinition{
		Group:    s.Group,
		Versions: make([]sdkmanifest.VersionDefinition, len(s.Versions)),
	}
	if len(s.Kinds) > 0 {
		data.Kinds = make(map[string]sdkmanifest.KindDefinition, len(s.Kinds))
	}
	for name, kind := range s.Kinds {
		d, err := kindToSDK(name, kind)
		if err != nil {
			return sdkmanifest.GroupDefinition{}, err
		}
		data.Kinds[name] = d
	}
	// Versions
	for idx, version := range s.Versions {
		v := sdkmanifest.VersionDefinition{
			Name:   version.Name,
			Served: true,
		}
		if version.Rewrite != nil {
			if version.Served != nil || version.Openapi != nil {
				return sdkmanifest.GroupDefinition{}, fmt.Errorf("rewrite version %q must only declare name and rewrite", version.Name)
			}
			if *version.Rewrite == "" {
				return sdkmanifest.GroupDefinition{}, fmt.Errorf("rewrite version %q has an empty target", version.Name)
			}
			data.Versions[idx] = sdkmanifest.VersionDefinition{Name: version.Name, Rewrite: *version.Rewrite}
			continue
		}
		if version.Served != nil {
			v.Served = *version.Served
		}

		if version.Openapi != nil {
			raw, err := json.Marshal(version.Openapi, jsonv1.DefaultOptionsV1())
			if err != nil {
				return sdkmanifest.GroupDefinition{}, err
			}
			if err := json.Unmarshal(raw, &v.OpenAPI, jsonv1.DefaultOptionsV1()); err != nil {
				return sdkmanifest.GroupDefinition{}, err
			}
			manifestutil.PreserveOperationExtensions(v.OpenAPI.Paths, version.Openapi.Paths)
			// paths is always serialized (it is required), so normalize an empty map back to nil
			if len(v.OpenAPI.Paths) == 0 {
				v.OpenAPI.Paths = nil
			}
		}
		data.Versions[idx] = v
	}
	if s.PreferredVersion != nil {
		data.PreferredVersion = *s.PreferredVersion
	} else {
		for _, v := range data.Versions {
			if v.Served && (data.PreferredVersion == "" || kversion.CompareKubeAwareVersionStrings(v.Name, data.PreferredVersion) > 0) {
				data.PreferredVersion = v.Name
			}
		}
	}
	return data, data.Validate()
}

// GroupDefinitionFromManifest converts a runtime group to an inline v1alpha1 API.
func GroupDefinitionFromManifest(data sdkmanifest.GroupDefinition) (*PluginManifestGroupDefinition, error) {
	group := PluginManifestGroupDefinition{
		Group:    data.Group,
		Versions: make([]PluginManifestVersionDefinition, 0, len(data.Versions)),
	}
	if len(data.Kinds) > 0 {
		group.Kinds = make(map[string]PluginManifestKindDefinition, len(data.Kinds))
	}
	for name, kind := range data.Kinds {
		d, err := kindFromSDK(name, kind)
		if err != nil {
			return nil, err
		}
		group.Kinds[name] = d
	}
	if data.PreferredVersion != "" {
		group.PreferredVersion = &data.PreferredVersion
	}
	// Versions
	for _, version := range data.Versions {
		if version.Rewrite != "" {
			group.Versions = append(group.Versions, PluginManifestVersionDefinition{Name: version.Name, Rewrite: &version.Rewrite})
			continue
		}
		ver := PluginManifestVersionDefinition{
			Name:   version.Name,
			Served: &version.Served,
		}

		if !version.OpenAPI.IsZero() {
			raw, err := json.Marshal(version.OpenAPI, jsonv1.DefaultOptionsV1())
			if err != nil {
				return nil, err
			}
			// Preserve large integers instead of rounding them through float64.
			if err := json.Unmarshal(raw, &ver.Openapi, jsonv1.DefaultOptionsV1(), manifestutil.JSONNumbers); err != nil {
				return nil, err
			}
			manifestutil.RestoreOperationExtensions(ver.Openapi.Paths, version.OpenAPI.Paths)
			// paths is required by the schema, so never serialize it as null
			if ver.Openapi.Paths == nil {
				ver.Openapi.Paths = map[string]any{}
			}
		}

		group.Versions = append(group.Versions, ver)
	}
	return &group, nil
}
