package manifest

import (
	"errors"
	"fmt"
	"slices"

	sdkresource "github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// KindDefinition describes a single kind across all versions of a group.
type KindDefinition struct {
	// Resource is the all-lowercase plural used as the resource in the k8s GroupVersionResource URL (e.g. "issues").
	Resource string

	// Plural is the capitalized, human readable plural version of `kind` (e.g. "Issues"). Plural is required.
	Plural string

	// ClusterScoped configures a cluster-wide kind. Nil means namespaced.
	ClusterScoped *ClusterScopedKind

	// FolderScoped declares whether resources of this kind are scoped to folders.
	// It is only meaningful for namespaced kinds and cannot be enabled for cluster-scoped kinds.
	// A nil value defaults to true (folder-scoped). Set it to a pointer to false to opt out
	// of folder support.
	FolderScoped *bool

	// FixedNames are names of objects of this kind that are never stored: the app
	// answers requests for them itself. A route at exactly <plural>/<name> is
	// allowed for each, which would otherwise be rejected for shadowing the
	// kind's own resource.
	FixedNames []string

	// NamingStrategy declares what the name of an object of this kind means, and that access to
	// the object follows from it. A nil value means access does not follow from the name.
	NamingStrategy *NamingStrategy

	// Versions maps each concrete API version of this kind to its schema and field mappings.
	Versions map[string]VersionedKindDefinition

	// Capabilities applies to all versions of the kind.
	Capabilities KindCapabilities

	// Hooks apply to this kind across versions.
	Hooks KindHooks
}

// ClusterScopedKind configures access to a cluster-wide kind.
type ClusterScopedKind struct {
	// UserReadable allows end users to get and list this kind.
	UserReadable bool
}

// NamingStrategyModeOwner is the naming strategy of a kind whose objects are named for their owner.
const NamingStrategyModeOwner = "owner"

// NamingStrategy declares what the name of an object of a kind means. Mode says
// which strategy it is, and the field of that mode holds its settings.
type NamingStrategy struct {
	// Mode is the strategy. The only one so far is NamingStrategyModeOwner.
	Mode string
	// Owner is set when Mode is NamingStrategyModeOwner.
	Owner *OwnerNamingStrategy
}

// OwnerNamingStrategy is the naming strategy of a kind whose objects are named
// for their owner (see resource.OwnerReference): user-<id>, team-<id> or namespace.
type OwnerNamingStrategy struct {
	// Owners are the kinds of owner a name can have.
	// A name that does not parse as one of them is not accessible, except the kind's FixedNames.
	Owners []sdkresource.Owner
	// AllowOrgAdmin lets an org admin do anything to the kind, whoever owns the object.
	AllowOrgAdmin bool
}

// HasFixedName reports whether name is one of the kind's fixed names.
func (m KindDefinition) HasFixedName(name string) bool {
	return slices.Contains(m.FixedNames, name)
}

func (k KindDefinition) validateSettings() error {
	if k.ClusterScoped != nil && k.FolderScoped != nil && *k.FolderScoped {
		return errors.New("clusterScoped and folderScoped cannot both be enabled")
	}
	strategy := k.NamingStrategy
	if strategy == nil {
		return nil
	}
	if strategy.Mode != NamingStrategyModeOwner {
		return fmt.Errorf("unknown naming strategy %q", strategy.Mode)
	}
	if strategy.Owner == nil || len(strategy.Owner.Owners) == 0 {
		return errors.New("owner naming strategy requires at least one owner")
	}
	for _, owner := range strategy.Owner.Owners {
		switch owner {
		case sdkresource.UserResourceOwner, sdkresource.TeamResourceOwner, sdkresource.NamespaceResourceOwner:
		default:
			return fmt.Errorf("unknown owner %q", owner)
		}
	}
	return nil
}
