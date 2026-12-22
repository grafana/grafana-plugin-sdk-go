// Package datasource is a stub of plugin SDK v0's datasource package.
package datasource

import (
	"context"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
)

// InstanceFactoryFunc makes data source instances.
type InstanceFactoryFunc func(ctx context.Context, settings backend.DataSourceInstanceSettings) (instancemgmt.Instance, error)

// ManageOpts are the options of Manage.
type ManageOpts struct{ MaxConcurrent int }

// Manage serves a data source.
func Manage(pluginID string, factory InstanceFactoryFunc, opts ManageOpts) error { return nil }
