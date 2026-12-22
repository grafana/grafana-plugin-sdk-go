// Package instancemgmt is a stub of plugin SDK v0's instance management.
package instancemgmt

// Instance is a plugin instance.
type Instance any

// InstanceDisposer is an instance with cleanup.
type InstanceDisposer interface{ Dispose() }
