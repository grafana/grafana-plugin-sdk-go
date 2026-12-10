// Package optionaldeps holds a test that keeps opt-in dependencies opt-in.
//
// Packages data/arrow and resourcebus/nats wrap large modules (arrow-go and nats). A plugin
// links those modules only if it imports one of these packages itself. The test fails if any
// other package in this module links them, directly or through another dependency.
//
// golangci-lint's depguard rule (see .golangci.toml) reports direct imports in the editor.
// This test also catches the indirect ones.
package optionaldeps
