package serve

import (
	plugin "github.com/hashicorp/go-plugin"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

// ProtocolVersion is the current (latest) supported protocol version.
const ProtocolVersion = 2

// Handshake is the HandshakeConfig Grafana and plugins negotiate with. It is the same for every protocol generation: the go-plugin protocol version stays 2.
var Handshake = plugin.HandshakeConfig{
	ProtocolVersion:  ProtocolVersion,
	MagicCookieKey:   settings.GoPluginCookieKey,
	MagicCookieValue: settings.GoPluginCookieValue,
}
