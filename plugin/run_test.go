package plugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/build/buildinfo"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/health"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/serve"
	"github.com/grafana/grafana-plugin-sdk-go/v3/apiclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

// fakeApp is a minimal app.App which records the Config it was created with and
// exposes a Runnable whose lifecycle the test can observe.
type fakeApp struct {
	cfg    app.Config
	runner app.Runnable
	named  map[string]app.Runnable
}

func (a *fakeApp) NamedRunners() map[string]app.Runnable { return a.named }

func (*fakeApp) HealthChecks() []health.Check                          { return nil }
func (*fakeApp) Validate(context.Context, *app.AdmissionRequest) error { return nil }
func (*fakeApp) Mutate(context.Context, *app.AdmissionRequest) (*app.MutatingResponse, error) {
	return nil, app.ErrNotImplemented
}
func (*fakeApp) Convert(context.Context, app.ConversionRequest) (*app.RawObject, error) {
	return nil, app.ErrNotImplemented
}
func (*fakeApp) CallCustomRoute(context.Context, app.CustomRouteResponseWriter, *app.CustomRouteRequest) error {
	return app.ErrCustomRouteNotFound
}
func (*fakeApp) ManagedKinds() []resource.Kind { return nil }
func (a *fakeApp) Runner() app.Runnable        { return a.runner }

var _ app.App = (*fakeApp)(nil)

// fakeRunner records that it was run, and blocks until its context is cancelled.
type fakeRunner struct {
	started chan struct{}
	done    chan struct{}
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{started: make(chan struct{}), done: make(chan struct{})}
}

func (r *fakeRunner) Run(ctx context.Context) error {
	close(r.started)
	defer close(r.done)
	<-ctx.Done()
	return ctx.Err()
}

// fakeProvider is a minimal app.Provider.
type fakeProvider struct {
	manifest       app.Manifest
	specificConfig app.SpecificConfig
	app            *fakeApp
	newAppErr      error
}

func (p *fakeProvider) Manifest() app.Manifest             { return p.manifest }
func (p *fakeProvider) SpecificConfig() app.SpecificConfig { return p.specificConfig }
func (p *fakeProvider) NewApp(cfg app.Config) (app.App, error) {
	if p.newAppErr != nil {
		return nil, p.newAppErr
	}
	p.app.cfg = cfg
	return p.app, nil
}

var _ app.Provider = (*fakeProvider)(nil)

func newFakeProvider(appName string) *fakeProvider {
	return &fakeProvider{
		manifest: app.Manifest{
			ManifestData: &app.ManifestData{AppName: appName, Group: appName + ".grafana.app"},
			Location:     app.ManifestLocation{Type: app.ManifestLocationEmbedded},
		},
		app: &fakeApp{runner: newFakeRunner()},
	}
}

// stubManage replaces the package-level manage for the duration of the test,
// recording the arguments Run passed to it and returning err.
type manageCall struct {
	called   bool
	pluginID string
	opts     serve.Options
}

func stubManage(t *testing.T, err error) *manageCall {
	t.Helper()
	call := &manageCall{}
	orig := manage
	manage = func(opts serve.Options) error {
		call.called = true
		call.pluginID = opts.PluginID
		call.opts = opts
		return err
	}
	t.Cleanup(func() { manage = orig })
	return call
}

func TestRun(t *testing.T) {
	t.Run("manages the plugin using the manifest app name", func(t *testing.T) {
		call := stubManage(t, nil)
		p := newFakeProvider("my-app")

		if err := Run(p, WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}

		if call.pluginID != "my-app" {
			t.Errorf("expected pluginID %q, got %q", "my-app", call.pluginID)
		}
		// appadapter serves the plugin v3 services, and nothing else.
		if got := len(call.opts.Plugins); got != 4 {
			t.Errorf("expected the four plugin v3 services, got %d", got)
		}
		if !call.opts.Authentication.InsecureSkipAuthentication {
			t.Error("expected Run to pass the plugin SDK its authentication settings")
		}
	})

	t.Run("passes manifest data, client generator and specific config to NewApp", func(t *testing.T) {
		stubManage(t, nil)
		p := newFakeProvider("my-app")
		p.specificConfig = "specific"
		clients := testClientGenerator(t)

		if err := Run(p, WithClientGenerator(clients), WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}

		got := p.app.cfg
		if got.ClientGenerator != clients {
			t.Errorf("expected the client generator to be passed through, got %v", got.ClientGenerator)
		}
		if got.ManifestData.AppName != "my-app" {
			t.Errorf("expected manifest data to be passed through, got %+v", got.ManifestData)
		}
		if got.SpecificConfig != "specific" {
			t.Errorf("expected specific config to be passed through, got %v", got.SpecificConfig)
		}
	})

	t.Run("runs the app runner and stops it when Manage returns", func(t *testing.T) {
		stubManage(t, nil)
		p := newFakeProvider("my-app")
		runner := p.app.runner.(*fakeRunner)

		if err := Run(p, WithClientGenerator(testClientGenerator(t)), WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}

		select {
		case <-runner.started:
		default:
			t.Error("expected the app runner to have been started")
		}
		select {
		case <-runner.done:
		default:
			t.Error("expected the app runner to have been stopped before Run returned")
		}
	})

	t.Run("runs only the targeted named runner", func(t *testing.T) {
		stubManage(t, nil)
		p := newFakeProvider("my-app")
		all := p.app.runner.(*fakeRunner)
		named := newFakeRunner()
		other := newFakeRunner()
		p.app.named = map[string]app.Runnable{"one": named, "two": other}

		if err := Run(p, WithClientGenerator(testClientGenerator(t)), WithInsecureSkipAuthentication(), WithTarget("one")); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		for name, r := range map[string]*fakeRunner{"all": all, "two": other} {
			select {
			case <-r.started:
				t.Errorf("expected runner %q not to be started", name)
			default:
			}
		}
		select {
		case <-named.done:
		default:
			t.Error("expected the targeted runner to have run and stopped")
		}
	})

	t.Run("reads the target from the environment", func(t *testing.T) {
		stubManage(t, nil)
		t.Setenv(EnvVarTarget, "one")
		p := newFakeProvider("my-app")
		named := newFakeRunner()
		p.app.named = map[string]app.Runnable{"one": named}

		if err := Run(p, WithClientGenerator(testClientGenerator(t)), WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		select {
		case <-named.started:
		default:
			t.Error("expected the targeted runner to have been started")
		}
	})

	t.Run("runs multiple targets from a comma-separated environment variable", func(t *testing.T) {
		stubManage(t, nil)
		t.Setenv(EnvVarTarget, " one, two ,one")
		p := newFakeProvider("my-app")
		one, two, three := newFakeRunner(), newFakeRunner(), newFakeRunner()
		p.app.named = map[string]app.Runnable{"one": one, "two": two, "three": three}

		if err := Run(p, WithClientGenerator(testClientGenerator(t)), WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		for name, r := range map[string]*fakeRunner{"one": one, "two": two} {
			select {
			case <-r.started:
			default:
				t.Errorf("expected runner %q to have been started", name)
			}
		}
		select {
		case <-three.started:
			t.Error("expected runner three not to be started")
		default:
		}
	})

	t.Run("target none runs nothing", func(t *testing.T) {
		call := stubManage(t, nil)
		p := newFakeProvider("my-app")
		all := p.app.runner.(*fakeRunner)

		if err := Run(p, WithClientGenerator(testClientGenerator(t)), WithInsecureSkipAuthentication(), WithTarget(TargetNone)); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		select {
		case <-all.started:
			t.Error("expected the app runner not to be started")
		default:
		}
		if !call.called {
			t.Error("expected Manage to be called")
		}
	})

	t.Run("all and none cannot be combined", func(t *testing.T) {
		stubManage(t, nil)
		for _, targets := range [][]string{{"all", "one"}, {"one", "none"}} {
			p := newFakeProvider("my-app")
			p.app.named = map[string]app.Runnable{"one": newFakeRunner()}
			if err := Run(p, WithInsecureSkipAuthentication(), WithTarget(targets...)); err == nil {
				t.Errorf("expected an error for targets %v", targets)
			}
		}
	})

	t.Run("target all runs the whole app runner", func(t *testing.T) {
		stubManage(t, nil)
		p := newFakeProvider("my-app")
		all := p.app.runner.(*fakeRunner)

		if err := Run(p, WithClientGenerator(testClientGenerator(t)), WithInsecureSkipAuthentication(), WithTarget(TargetAll)); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		select {
		case <-all.started:
		default:
			t.Error("expected the app runner to have been started")
		}
	})

	t.Run("returns an error for an unknown target", func(t *testing.T) {
		call := stubManage(t, nil)
		p := newFakeProvider("my-app")
		p.app.named = map[string]app.Runnable{"one": newFakeRunner()}

		err := Run(p, WithInsecureSkipAuthentication(), WithTarget("nope"))
		if err == nil || !strings.Contains(err.Error(), `unknown target "nope"`) || !strings.Contains(err.Error(), "one") {
			t.Fatalf("expected unknown target error listing targets, got %v", err)
		}
		if call.called {
			t.Error("expected Manage not to be called")
		}
	})

	t.Run("does not start the app runner without api access", func(t *testing.T) {
		stubManage(t, nil)
		// NewAPIClient needs a router URL.
		t.Setenv(auth.EnvVarAPIAccessRouterURL, "")
		t.Setenv(legacyAPIAccessEnvVars[auth.EnvVarAPIAccessRouterURL], "")
		p := newFakeProvider("my-app")
		runner := p.app.runner.(*fakeRunner)

		if err := Run(p, WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}

		select {
		case <-runner.started:
			t.Error("expected the app runner not to be started")
		default:
		}
	})

	t.Run("honours WithPluginID", func(t *testing.T) {
		call := stubManage(t, nil)
		if err := Run(newFakeProvider("my-app"), WithPluginID("override-id"), WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		if call.pluginID != "override-id" {
			t.Errorf("expected pluginID %q, got %q", "override-id", call.pluginID)
		}
	})

	t.Run("serves plugin v3 with the authenticator", func(t *testing.T) {
		call := stubManage(t, nil)
		authenticator := authn.NewAccessTokenAuthenticator(authn.NewUnsafeAccessTokenVerifier(authn.VerifierConfig{}))

		if err := Run(newFakeProvider("my-app"), WithAuthenticator(authenticator)); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		if len(call.opts.Plugins) == 0 {
			t.Error("expected Run to serve the plugin v3 services")
		}
	})

	t.Run("builds the authenticator from the environment", func(t *testing.T) {
		call := stubManage(t, nil)
		t.Setenv(auth.EnvVarGrafanaJWKSURL, "https://auth.example.com/jwks")

		if err := Run(newFakeProvider("my-app")); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		if len(call.opts.Plugins) == 0 {
			t.Error("expected Run to serve the plugin v3 services")
		}
	})

	t.Run("authenticates with the manifest-derived plugin ID as an audience", func(t *testing.T) {
		call := stubManage(t, nil)
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(auth.EnvVarGrafanaJWKS, testJWKS(t, jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test", Algorithm: string(jose.ES256), Use: "sig"}))

		if err := Run(newFakeProvider("my-app")); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		admission := serveAdmission(t, call.opts)

		for _, tt := range []struct {
			audience string
			want     codes.Code
		}{
			// The API group is accepted for requests to that group.
			{audience: "my-app.grafana.app", want: codes.OK},
			// The plugin ID covers every API group the plugin serves.
			{audience: "my-app", want: codes.OK},
			{audience: "other-app", want: codes.Unauthenticated},
		} {
			ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", signTestToken(t, key, "test", tt.audience)))
			req := pluginv3.AdmissionReviewRequest_builder{
				Kind:        pluginv3.GroupVersionKind_builder{Group: new("my-app.grafana.app")}.Build(),
				ObjectBytes: []byte(`{"metadata":{"namespace":"stacks-1"}}`),
			}.Build()
			_, err := admission.AdmissionReview(ctx, req)
			if got := status.Code(err); got != tt.want {
				t.Errorf("audience %q: expected %v, got %v (%v)", tt.audience, tt.want, got, err)
			}
		}
	})

	t.Run("rejects an invalid signing keys URL even when skipping authentication", func(t *testing.T) {
		stubManage(t, nil)
		t.Setenv(auth.EnvVarGrafanaJWKSURL, "ftp://auth.example.com/jwks")

		err := Run(newFakeProvider("my-app"), WithInsecureSkipAuthentication())
		if err == nil || !strings.Contains(err.Error(), "unsupported scheme") {
			t.Fatalf("expected an unsupported scheme error, got %v", err)
		}
	})

	t.Run("skips authentication when the host asks for local development", func(t *testing.T) {
		call := stubManage(t, nil)
		t.Setenv(auth.EnvVarInsecureSkipAuthentication, "true")

		if err := Run(newFakeProvider("my-app")); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		if len(call.opts.Plugins) == 0 {
			t.Error("expected Run to serve the plugin v3 services")
		}
	})

	t.Run("starts without an authenticator, rejecting plugin v3 requests", func(t *testing.T) {
		for _, tt := range []struct {
			name      string
			skipValue string
		}{
			{name: "nothing configured"},
			// Only "true" skips authentication.
			{name: "skip not \"true\"", skipValue: "1"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				call := stubManage(t, nil)
				t.Setenv(auth.EnvVarInsecureSkipAuthentication, tt.skipValue)

				if err := Run(newFakeProvider("my-app")); err != nil {
					t.Fatalf("Run returned error: %v", err)
				}
				admission := serveAdmission(t, call.opts)

				for _, md := range []metadata.MD{nil, metadata.Pairs("x-access-token", "token")} {
					ctx := metadata.NewOutgoingContext(context.Background(), md)
					req := pluginv3.AdmissionReviewRequest_builder{
						Kind: pluginv3.GroupVersionKind_builder{Group: new("my-app.grafana.app")}.Build(),
					}.Build()
					_, err := admission.AdmissionReview(ctx, req)
					if got := status.Code(err); got != codes.FailedPrecondition {
						t.Errorf("metadata %v: expected %v, got %v (%v)", md, codes.FailedPrecondition, got, err)
					}
				}
			})
		}
	})

	t.Run("defaults the plugin ID to the plugin.json ID from the build", func(t *testing.T) {
		call := stubManage(t, nil)
		orig := buildinfo.GetBuildInfo
		buildinfo.GetBuildInfo = func() (buildinfo.Info, error) { return buildinfo.Info{PluginID: "my-plugin-json-id"}, nil }
		t.Cleanup(func() { buildinfo.GetBuildInfo = orig })

		if err := Run(newFakeProvider("my-app"), WithInsecureSkipAuthentication()); err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
		if call.pluginID != "my-plugin-json-id" {
			t.Errorf("expected pluginID %q, got %q", "my-plugin-json-id", call.pluginID)
		}
	})

	t.Run("errors", func(t *testing.T) {
		newAppErr := errors.New("new app failed")
		manageErr := errors.New("manage failed")

		for _, tt := range []struct {
			name      string
			provider  app.Provider
			opts      []RunOption
			manageErr error
			wantErr   error
			wantMsg   string
		}{
			{
				name:    "nil provider",
				wantMsg: "provider cannot be nil",
			},
			{
				name:     "manifest without embedded data",
				provider: &fakeProvider{manifest: app.Manifest{Location: app.ManifestLocation{Type: app.ManifestLocationFilePath, Path: "manifest.json"}}},
				wantMsg:  "embedded manifest required",
			},
			{
				name:     "NewApp fails",
				provider: &fakeProvider{manifest: newFakeProvider("my-app").manifest, newAppErr: newAppErr},
				wantErr:  newAppErr,
			},
			{
				name:      "Manage fails",
				provider:  newFakeProvider("my-app"),
				manageErr: manageErr,
				wantErr:   manageErr,
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				stubManage(t, tt.manageErr)

				err := Run(tt.provider, append(tt.opts, WithInsecureSkipAuthentication())...)
				if err == nil {
					t.Fatal("expected an error")
				}
				if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
					t.Errorf("expected error %v, got %v", tt.wantErr, err)
				}
				if tt.wantMsg != "" && err.Error() != tt.wantMsg {
					t.Errorf("expected error %q, got %q", tt.wantMsg, err.Error())
				}
			})
		}
	})
}

// serveAdmission serves the v3 plugins over an in-memory gRPC connection,
// authenticated as the plugin SDK does, and returns an admission client for them.
func serveAdmission(t *testing.T, opts serve.Options) pluginv3.AdmissionServiceClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	authenticator := auth.NewRequestAuthenticator(opts.Authentication)
	server := grpc.NewServer(
		grpc.UnaryInterceptor(authenticator.UnaryServerInterceptor()),
		grpc.StreamInterceptor(authenticator.StreamServerInterceptor()),
	)
	for name, p := range opts.Plugins {
		if err := p.(goplugin.GRPCPlugin).GRPCServer(nil, server); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(); _ = listener.Close() })
	conn, err := grpc.NewClient("passthrough:///bufnet", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return pluginv3.NewAdmissionServiceClient(conn)
}

func testJWKS(t *testing.T, keys ...jose.JSONWebKey) string {
	t.Helper()
	raw, err := json.Marshal(jose.JSONWebKeySet{Keys: keys})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func signTestToken(t *testing.T, key *ecdsa.PrivateKey, keyID, audience string) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)).WithHeader("kid", keyID))
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(jwt.Claims{Subject: "access-policy:grafana", Audience: jwt.Audience{audience}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour))}).
		Claims(authn.AccessTokenClaims{Namespace: "stacks-1"}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// testClientGenerator returns clients for an API server that is never called.
func testClientGenerator(t *testing.T) resource.ClientGenerator {
	t.Helper()
	api, err := apiclient.NewHTTPAPIClient("https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	return BuildClientGenerator(api)
}
