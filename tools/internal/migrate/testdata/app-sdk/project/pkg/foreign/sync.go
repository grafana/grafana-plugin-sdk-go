// Package foreign uses clients that another package generated for app-sdk, for kinds the app does
// not host.
package foreign

import (
	"context"

	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"

	folderv1 "example.com/project/pkg/foreign/folder/v1"
)

// Syncer reads folders. Its client becomes v3's typed client for the copied Folder type.
type Syncer struct {
	Folders *folderv1.FolderClient
}

// New builds the syncer on a generator that becomes a registry.
func New(gen resource.ClientGenerator) (*Syncer, error) {
	folders, err := folderv1.NewFolderClientFromGenerator(gen)
	if err != nil {
		return nil, err
	}
	return &Syncer{Folders: folders}, nil
}

// Title gets a folder's title.
func (s *Syncer) Title(ctx context.Context, namespace, name string) (string, error) {
	f, err := s.Folders.Get(ctx, resource.Identifier{Namespace: namespace, Name: name})
	if err != nil {
		return "", err
	}
	return f.Spec.Title, nil
}

// Count lists folders: v3's typed client lists them untyped, so it is marked.
func (s *Syncer) Count(ctx context.Context, namespace string) int {
	l, err := s.Folders.List(ctx, namespace)
	if err != nil {
		return 0
	}
	return len(l.Items)
}

// Run builds the syncer from the plugin's generator, which becomes a registry.
func Run() error {
	gen := plugin.BuildClientGenerator("kubeconfig")
	_, err := New(gen)
	return err
}

// Gadgets has no error to return, so its generator stays, and so does the gadget client.
func Gadgets() *folderv1.GadgetClient {
	gen := plugin.BuildClientGenerator("kubeconfig")
	c, _ := folderv1.NewGadgetClientFromGenerator(gen)
	return c
}
