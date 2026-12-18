package grpcplugin

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	goplugin "github.com/hashicorp/go-plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

type dataTestServer struct {
	pluginproto.UnimplementedQueryChunkedDataServer
	run func(*pluginproto.QueryChunkedDataRequest, grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error
}

func (s *dataTestServer) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	return s.run(req, stream)
}

func TestDataClient(t *testing.T) {
	constructors := map[string]func(*testing.T, *grpc.ClientConn) Client{
		"connection": func(t *testing.T, conn *grpc.ClientConn) Client {
			t.Helper()
			client, err := NewClientV3FromConn(conn, ClientV3Options{})
			require.NoError(t, err)
			return client
		},
		"dispensed": func(t *testing.T, conn *grpc.ClientConn) Client {
			t.Helper()
			protocol := &testClientProtocol{plugins: map[string]any{}}
			for key, p := range ClientPluginSet() {
				client, err := p.(goplugin.GRPCPlugin).GRPCClient(t.Context(), nil, conn)
				require.NoError(t, err)
				protocol.plugins[key] = client
			}
			client, err := NewClientV3(protocol, ClientV3Options{})
			require.NoError(t, err)
			return client
		},
	}
	for name, construct := range constructors {
		t.Run(name, func(t *testing.T) {
			req := pluginproto.QueryChunkedDataRequest_builder{
				Resource: pluginproto.ResourceObject_builder{Group: new(delegationGroup), Version: new("v1"), Namespace: new("stacks-1")}.Build(),
				Queries:  []*pluginproto.DataQuery{pluginproto.DataQuery_builder{RefId: new("A"), Json: []byte(`{"query":"test"}`)}.Build()},
			}.Build()
			t.Run("streams chunks", func(t *testing.T) {
				received := make(chan *pluginproto.QueryChunkedDataRequest, 1)
				chunks := []*pluginproto.QueryChunkedDataResponse{
					pluginproto.QueryChunkedDataResponse_builder{RefId: new("A"), FrameId: new("1"), Frame: []byte(`{"data":1}`)}.Build(),
					pluginproto.QueryChunkedDataResponse_builder{RefId: new("A"), FrameId: new("1"), Frame: []byte(`{"data":2}`)}.Build(),
				}
				server := &dataTestServer{run: func(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
					received <- req
					for _, chunk := range chunks {
						if err := stream.Send(chunk); err != nil {
							return err
						}
					}
					return nil
				}}
				client := construct(t, delegationConn(t, testServerOptions{DataServer: server, InsecureSkipAuthentication: true}))
				stream, err := client.QueryChunkedData(t.Context(), req)
				require.NoError(t, err)
				for _, want := range chunks {
					got, err := stream.Recv()
					require.NoError(t, err)
					require.True(t, proto.Equal(want, got))
				}
				_, err = stream.Recv()
				require.ErrorIs(t, err, io.EOF)
				require.True(t, proto.Equal(req, <-received))
			})
			t.Run("cancellation reaches server", func(t *testing.T) {
				stopped := make(chan struct{})
				server := &dataTestServer{run: func(_ *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
					if err := stream.Send(pluginproto.QueryChunkedDataResponse_builder{RefId: new("A")}.Build()); err != nil {
						return err
					}
					<-stream.Context().Done()
					close(stopped)
					return stream.Context().Err()
				}}
				client := construct(t, delegationConn(t, testServerOptions{DataServer: server, InsecureSkipAuthentication: true}))
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				stream, err := client.QueryChunkedData(ctx, req)
				require.NoError(t, err)
				_, err = stream.Recv()
				require.NoError(t, err)
				cancel()
				_, err = stream.Recv()
				require.Equal(t, codes.Canceled, status.Code(err))
				select {
				case <-stopped:
				case <-time.After(5 * time.Second):
					t.Fatal("server did not observe cancellation")
				}
			})
			t.Run("unconfigured service", func(t *testing.T) {
				client := construct(t, delegationConn(t, testServerOptions{InsecureSkipAuthentication: true}))
				stream, err := client.QueryChunkedData(t.Context(), req)
				if err == nil {
					_, err = stream.Recv()
				}
				require.Equal(t, codes.Unimplemented, status.Code(err))
			})
		})
	}
}

func TestDataClientExchangeScope(t *testing.T) {
	caller := &testCallerInfo{AuthInfo: authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{Rest: authn.AccessTokenClaims{Namespace: "stacks-1"}}), access: "caller-token"}
	for _, tc := range []struct {
		name, group, namespace, pluginID, wantAudience, wantErr string
	}{
		{name: "settings group", group: delegationGroup, namespace: "stacks-1", wantAudience: delegationGroup},
		{name: "plugin audience", group: delegationGroup, namespace: "stacks-1", pluginID: "example-plugin", wantAudience: "example-plugin"},
		{name: "no group", namespace: "stacks-1", pluginID: "example-plugin", wantErr: "requires group and version"},
		{name: "caller namespace", group: delegationGroup, wantAudience: delegationGroup},
		{name: "no group or plugin ID", wantErr: "requires group and version"},
		{name: "wrong group", group: "other.app", pluginID: "example-plugin", wantErr: "is not served"},
		{name: "wrong namespace", group: delegationGroup, namespace: "stacks-2", wantErr: "does not cover"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client, err := WithAuthentication(&clientV3{data: unimplementedDataClient{}}, ClientV3Options{
				PluginID: tc.pluginID, Groups: []string{delegationGroup},
				TokenExchanger: tokenExchangerFunc(func(_ context.Context, req authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
					calls++
					require.Equal(t, []string{tc.wantAudience}, req.Audiences)
					require.Equal(t, "stacks-1", req.Namespace)
					require.Equal(t, "caller-token", req.SubjectToken)
					return &authn.TokenExchangeResponse{Token: "exchanged"}, nil
				}),
			})
			require.NoError(t, err)
			_, err = client.QueryChunkedData(types.WithAuthInfo(t.Context(), caller), pluginproto.QueryChunkedDataRequest_builder{
				Resource: pluginproto.ResourceObject_builder{Group: new(tc.group), Version: new("v1"), Namespace: new(tc.namespace)}.Build(),
			}.Build())
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Zero(t, calls)
			} else {
				require.Equal(t, codes.Unimplemented, status.Code(err))
				require.Equal(t, 1, calls)
			}
		})
	}
}

func TestDataClientMissingRegistration(t *testing.T) {
	protocol := &testClientProtocol{plugins: map[string]any{
		pluginKeyAdmission:  pluginproto.NewAdmissionServiceClient(nil),
		pluginKeyConversion: pluginproto.NewConversionServiceClient(nil),
		pluginKeyRouter:     pluginproto.NewRouteServiceClient(nil),
	}}
	client, err := NewClientV3(protocol, ClientV3Options{})
	require.NoError(t, err)
	_, err = client.QueryChunkedData(t.Context(), pluginproto.QueryChunkedDataRequest_builder{}.Build())
	require.Equal(t, codes.Unimplemented, status.Code(err))
}
