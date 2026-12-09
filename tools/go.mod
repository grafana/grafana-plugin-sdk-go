module github.com/grafana/grafana-plugin-sdk-go/tools/v3

go 1.27.3

require (
	github.com/grafana/grafana-plugin-sdk-go/v3 v3.0.0-00010101000000-000000000000
	github.com/magefile/mage v1.17.2
	github.com/stretchr/testify v1.12.1
	github.com/unknwon/bra v0.0.0-20200517080246-1e3013ecaff8
	github.com/urfave/cli v1.22.17
	golang.org/x/sys v0.50.0
)

require (
	github.com/BurntSushi/toml v1.6.0 // indirect
	github.com/chromedp/cdproto v0.0.0-20260922220944-a19bff23514f // indirect
	github.com/cpuguy83/go-md2man/v2 v2.0.7 // indirect
	github.com/elazarl/goproxy v1.9.5 // indirect
	github.com/getkin/kin-openapi v0.153.0 // indirect
	github.com/go-openapi/jsonpointer v1.0.3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/mux v1.8.1 // indirect
	github.com/russross/blackfriday/v2 v2.1.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/unknwon/com v1.0.1 // indirect
	github.com/unknwon/log v0.0.0-20200308114134-929b1006e34a // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	go.yaml.in/yaml/v4 v4.0.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	gopkg.in/fsnotify/fsnotify.v1 v1.4.7 // indirect
)

// Until v3 is tagged, the tools build against the runtime module in this repository.
replace github.com/grafana/grafana-plugin-sdk-go/v3 => ../
