// https://github.com/knative-extensions/net-kourier/blob/v0.46.5/pkg/envoy/api/http_connection_manager.go
package envoy

import (
	"time"

	accesslog_v3 "github.com/envoyproxy/go-control-plane/envoy/config/accesslog/v3"
	envoy_api_v3_core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	route "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	envoy_config_trace_v3 "github.com/envoyproxy/go-control-plane/envoy/config/trace/v3"
	accesslog_file_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/access_loggers/file/v3"
	hcm "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	"github.com/envoyproxy/go-control-plane/pkg/resource/v3"
	"github.com/envoyproxy/go-control-plane/pkg/wellknown"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// NewHTTPConnectionManager creates a new HttpConnectionManager that points to the given
// RouteConfig for further configuration.
func NewHTTPConnectionManager(
	routeConfigName string, enableAccessLog, enableProxyProtocol bool, idleTimeout time.Duration,
	serviceAccessLogTemplate, tracingCollectorEndpoint string,
) *hcm.HttpConnectionManager {
	filters := make([]*hcm.HttpFilter, 0, 1)

	// Append the Router filter at the end.
	filters = append(filters, &hcm.HttpFilter{
		Name: wellknown.Router,
		ConfigType: &hcm.HttpFilter_TypedConfig{TypedConfig: &anypb.Any{
			TypeUrl: "type.googleapis.com/envoy.extensions.filters.http.router.v3.Router",
		}},
	})

	mgr := &hcm.HttpConnectionManager{
		CodecType:   hcm.HttpConnectionManager_AUTO,
		StatPrefix:  "ingress_http",
		HttpFilters: filters,
		RouteSpecifier: &hcm.HttpConnectionManager_Rds{
			Rds: &hcm.Rds{
				ConfigSource: &envoy_api_v3_core.ConfigSource{
					ResourceApiVersion: resource.DefaultAPIVersion,
					ConfigSourceSpecifier: &envoy_api_v3_core.ConfigSource_Ads{
						Ads: &envoy_api_v3_core.AggregatedConfigSource{},
					},
					InitialFetchTimeout: durationpb.New(10 * time.Second),
				},
				RouteConfigName: routeConfigName,
			},
		},
		StreamIdleTimeout: durationpb.New(idleTimeout),
		XffNumTrustedHops: 0,
		UseRemoteAddress:  &wrapperspb.BoolValue{Value: true},
	}

	if enableProxyProtocol {
		// Force the connection manager to use the real remote address of the client connection.
		mgr.UseRemoteAddress = &wrapperspb.BoolValue{Value: true}
	}

	if enableAccessLog {
		// Write access logs to stdout by default.
		accessLog := &accesslog_file_v3.FileAccessLog{
			Path: "/dev/stdout",
		}

		if serviceAccessLogTemplate != "" {
			accessLog.AccessLogFormat = &accesslog_file_v3.FileAccessLog_LogFormat{
				LogFormat: &envoy_api_v3_core.SubstitutionFormatString{
					Format: &envoy_api_v3_core.SubstitutionFormatString_TextFormatSource{
						TextFormatSource: &envoy_api_v3_core.DataSource{
							Specifier: &envoy_api_v3_core.DataSource_InlineString{
								InlineString: serviceAccessLogTemplate,
							},
						},
					},
				},
			}
		}
		al, _ := anypb.New(accessLog)
		mgr.AccessLog = []*accesslog_v3.AccessLog{{
			Name: "envoy.file_access_log",
			ConfigType: &accesslog_v3.AccessLog_TypedConfig{
				TypedConfig: al,
			},
		}}
	}

	if tracingCollectorEndpoint != "" {
		mgr.GenerateRequestId = wrapperspb.Bool(true)

		zipkinConfig, _ := anypb.New(&envoy_config_trace_v3.ZipkinConfig{
			CollectorCluster:         "tracing-collector",
			CollectorEndpoint:        tracingCollectorEndpoint,
			SharedSpanContext:        wrapperspb.Bool(false),
			CollectorEndpointVersion: envoy_config_trace_v3.ZipkinConfig_HTTP_JSON,
		})

		mgr.Tracing = &hcm.HttpConnectionManager_Tracing{
			Provider: &envoy_config_trace_v3.Tracing_Http{
				Name: wellknown.Zipkin,
				ConfigType: &envoy_config_trace_v3.Tracing_Http_TypedConfig{
					TypedConfig: zipkinConfig,
				},
			},
		}
	}

	return mgr
}

// NewRouteConfig create a new RouteConfiguration with the given name and hosts.
func NewRouteConfig(name string, virtualHosts []*route.VirtualHost) *route.RouteConfiguration {
	return &route.RouteConfiguration{
		Name:         name,
		VirtualHosts: virtualHosts,
		// Without this validation we can generate routes that point to non-existing clusters
		// That causes some "no_cluster" errors in Envoy and the "TestUpdate"
		// in the Knative serving test suite fails sometimes.
		// Ref: https://github.com/knative/serving/blob/f6da03e5dfed78593c4f239c3c7d67c5d7c55267/test/conformance/ingress/update_test.go#L37
		ValidateClusters: wrapperspb.Bool(true),
	}
}
