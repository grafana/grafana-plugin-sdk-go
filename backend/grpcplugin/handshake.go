package grpcplugin

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
)

const (
	// ProtocolVersion is the current (latest) supported protocol version.
	ProtocolVersion = serve.ProtocolVersion

	// MagicCookieKey is the the magic cookie key that will be used for negotiating
	// between plugin host and client.
	// Should NEVER be changed.
	MagicCookieKey = serve.MagicCookieKey

	// MagicCookieValue is the the magic cookie value that will be used for negotiating
	// between plugin host and client.
	// Should NEVER be changed.
	MagicCookieValue = serve.MagicCookieValue
)

// handshake is the HandshakeConfig used to configure clients and servers.
var handshake = serve.Handshake
