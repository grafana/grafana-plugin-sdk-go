// Package optionaldeps holds tests that keep opt-in dependencies opt-in.
//
// Packages data/arrow and resourcebus/nats wrap large modules (arrow-go and nats). A plugin
// links those modules only if it imports one of these packages itself. The test fails if any
// other package in this module links them, directly or through another dependency.
//
// golangci-lint's depguard rule (see .golangci.toml) reports direct imports in the editor.
// This test also catches the indirect ones.
//
// A second test keeps the outbound HTTP stack (backend/httpclient, backend/proxy and the
// Prometheus client) out of backend and backend/datasource. Plugins link it only if they
// import backend/httpsettings, backend/middleware or the client packages themselves.
package optionaldeps
