// Package app is a stub of plugin SDK v0's app package.
package app

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
)

// InstanceFactoryFunc makes app instances.
type InstanceFactoryFunc func(ctx context.Context, settings backend.AppInstanceSettings) (instancemgmt.Instance, error)

// ManageOpts are the options of Manage.
type ManageOpts struct{ MaxConcurrent int }

// Manage serves an app.
func Manage(pluginID string, factory InstanceFactoryFunc, opts ManageOpts) error { return nil }
