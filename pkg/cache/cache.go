package cache

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"sync"
	"time"

	clusterconfig "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	coreconfig "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	endpointconfig "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	listenerconfig "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	routeconfig "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	routerhttp "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/router/v3"
	hcm "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	tcp_proxy "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/tcp_proxy/v3"
	tls "github.com/envoyproxy/go-control-plane/envoy/extensions/transport_sockets/tls/v3"
	typescache "github.com/envoyproxy/go-control-plane/pkg/cache/types"
	"github.com/envoyproxy/go-control-plane/pkg/cache/v3"
	"github.com/envoyproxy/go-control-plane/pkg/resource/v3"
	"github.com/envoyproxy/go-control-plane/pkg/server/stream/v3"
	"github.com/envoyproxy/go-control-plane/pkg/wellknown"
	proto "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"xds-server/pkg/cert"
	"xds-server/pkg/types"
)

type XDSConfigCache struct {
	cache       cache.SnapshotCache
	mutex       sync.RWMutex
	version     int64
	certManager *cert.CertificateManager
}

func NewXDSConfigCache() *XDSConfigCache {
	return &XDSConfigCache{
		cache:       cache.NewSnapshotCache(true, cache.IDHash{}, nil),
		certManager: cert.NewCertificateManager(),
	}
}

func (c *XDSConfigCache) UpdateConfig(nodeID string, config types.XDSConfig) error {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.version++

	log.Printf("Updating configuration for node %s, version %d", nodeID, c.version)
	log.Printf("Services count: %d", len(config.Services))
	for i, service := range config.Services {
		log.Printf("Service %d: name=%s, addresses=%v, port=%d, protocol=%s",
			i, service.Name, service.Addresses, service.Port, service.Protocol)
	}

	// First handle certificates
	if err := c.handleCertificates(config.Certificates); err != nil {
		return fmt.Errorf("failed to handle certificates: %v", err)
	}

	// Create cluster configurations
	clusters := c.buildClusters(config.Services)
	log.Printf("Built %d clusters", len(clusters))

	// Create endpoint configurations
	endpoints := c.buildEndpoints(config.Services)
	log.Printf("Built %d endpoints", len(endpoints))

	// Create route configurations
	routes := c.buildRoutes(config.Services)
	log.Printf("Built %d routes", len(routes))

	// Create listener configurations (including HTTPS)
	listeners := c.buildListeners(routes, config.HTTPSListener)
	log.Printf("Built %d listeners", len(listeners))

	// Create snapshot
	snapshot, err := cache.NewSnapshot(
		fmt.Sprintf("%d", c.version),
		map[resource.Type][]typescache.Resource{
			resource.ClusterType:  clusters,
			resource.EndpointType: endpoints,
			resource.RouteType:    routes,
			resource.ListenerType: listeners,
		},
	)
	if err != nil {
		return fmt.Errorf("failed to create snapshot: %v", err)
	}

	log.Printf("Setting snapshot for node %s with version %s", nodeID, snapshot.GetVersion(resource.ClusterType))
	return c.cache.SetSnapshot(context.Background(), nodeID, snapshot)
}

func (c *XDSConfigCache) handleCertificates(certs []types.CertificateConfig) error {
	for _, certConfig := range certs {
		if err := c.certManager.LoadCertificate(
			certConfig.Name,
			certConfig.Certificate,
			certConfig.PrivateKey,
		); err != nil {
			return err
		}
	}
	return nil
}

func (c *XDSConfigCache) buildClusters(services []types.Service) []typescache.Resource {
	var clusters []typescache.Resource

	for _, service := range services {
		cluster := &clusterconfig.Cluster{
			Name: service.Name,
			ClusterDiscoveryType: &clusterconfig.Cluster_Type{
				Type: clusterconfig.Cluster_STRICT_DNS,
			},
			ConnectTimeout: durationpb.New(5 * time.Second),
			LoadAssignment: &endpointconfig.ClusterLoadAssignment{
				ClusterName: service.Name,
				Endpoints: []*endpointconfig.LocalityLbEndpoints{{
					LbEndpoints: c.buildLbEndpoints(service.Addresses, service.Port, service.Protocol),
				}},
			},
			DnsLookupFamily: clusterconfig.Cluster_V4_ONLY,
		}

		// If it's an HTTPS service, add TLS configuration
		if service.Protocol == "https" {
			cluster.TransportSocket = c.buildTransportSocket()
		}

		clusters = append(clusters, cluster)
	}

	return clusters
}

func (c *XDSConfigCache) buildTransportSocket() *coreconfig.TransportSocket {
	return &coreconfig.TransportSocket{
		Name: "envoy.transport_sockets.tls",
		ConfigType: &coreconfig.TransportSocket_TypedConfig{
			TypedConfig: mustMarshalAny(&tls.UpstreamTlsContext{
				CommonTlsContext: &tls.CommonTlsContext{
					TlsParams: &tls.TlsParameters{
						TlsMinimumProtocolVersion: tls.TlsParameters_TLSv1_2,
						TlsMaximumProtocolVersion: tls.TlsParameters_TLSv1_3,
					},
					ValidationContextType: &tls.CommonTlsContext_ValidationContext{
						ValidationContext: &tls.CertificateValidationContext{
							TrustChainVerification: tls.CertificateValidationContext_ACCEPT_UNTRUSTED,
						},
					},
				},
			}),
		},
	}
}

func (c *XDSConfigCache) buildLbEndpoints(addresses []string, port uint32, protocol string) []*endpointconfig.LbEndpoint {
	var endpoints []*endpointconfig.LbEndpoint

	for _, addr := range addresses {
		endpoint := &endpointconfig.LbEndpoint{
			HostIdentifier: &endpointconfig.LbEndpoint_Endpoint{
				Endpoint: &endpointconfig.Endpoint{
					Address: &coreconfig.Address{
						Address: &coreconfig.Address_SocketAddress{
							SocketAddress: &coreconfig.SocketAddress{
								Protocol: coreconfig.SocketAddress_TCP,
								Address:  addr,
								PortSpecifier: &coreconfig.SocketAddress_PortValue{
									PortValue: port,
								},
							},
						},
					},
				},
			},
		}
		endpoints = append(endpoints, endpoint)
	}

	return endpoints
}

func (c *XDSConfigCache) buildEndpoints(services []types.Service) []typescache.Resource {
	var endpoints []typescache.Resource

	for _, service := range services {
		clusterLoadAssignment := &endpointconfig.ClusterLoadAssignment{
			ClusterName: service.Name,
			Endpoints: []*endpointconfig.LocalityLbEndpoints{{
				LbEndpoints: c.buildLbEndpoints(service.Addresses, service.Port, service.Protocol),
			}},
		}
		endpoints = append(endpoints, clusterLoadAssignment)
	}

	return endpoints
}

func (c *XDSConfigCache) buildRoutes(services []types.Service) []typescache.Resource {
	var routes []typescache.Resource

	// Create a default route that handles all services
	var virtualHosts []*routeconfig.VirtualHost

	for _, service := range services {
		virtualHost := &routeconfig.VirtualHost{
			Name:    service.Name + "_vhost",
			Domains: []string{"*"},
			Routes: []*routeconfig.Route{{
				Match: &routeconfig.RouteMatch{
					PathSpecifier: &routeconfig.RouteMatch_Prefix{
						Prefix: "/",
					},
				},
				Action: &routeconfig.Route_Route{
					Route: &routeconfig.RouteAction{
						ClusterSpecifier: &routeconfig.RouteAction_Cluster{
							Cluster: service.Name,
						},
					},
				},
			}},
		}
		virtualHosts = append(virtualHosts, virtualHost)
	}

	// Create a default route configuration that includes all services
	defaultRoute := &routeconfig.RouteConfiguration{
		Name:         "default_route",
		VirtualHosts: virtualHosts,
	}
	routes = append(routes, defaultRoute)

	return routes
}

func (c *XDSConfigCache) buildListeners(routes []typescache.Resource, httpsConfig *types.HTTPSListenerConfig) []typescache.Resource {
	var listeners []typescache.Resource

	// HTTP listener on port 10000 (standard Envoy HTTP port)
	httpListener := c.buildHTTPListener(10000, "default_route")
	listeners = append(listeners, httpListener)

	// HTTPS listener (if configured)
	if httpsConfig != nil {
		httpsListener := c.buildHTTPSListener(httpsConfig)
		listeners = append(listeners, httpsListener)
	}

	return listeners
}

func (c *XDSConfigCache) buildHTTPListener(port uint32, routeConfigName string) *listenerconfig.Listener {
	return &listenerconfig.Listener{
		Name: fmt.Sprintf("http_listener_%d", port),
		Address: &coreconfig.Address{
			Address: &coreconfig.Address_SocketAddress{
				SocketAddress: &coreconfig.SocketAddress{
					Protocol: coreconfig.SocketAddress_TCP,
					Address:  "0.0.0.0",
					PortSpecifier: &coreconfig.SocketAddress_PortValue{
						PortValue: port,
					},
				},
			},
		},
		FilterChains: []*listenerconfig.FilterChain{{
			Filters: []*listenerconfig.Filter{{
				Name: wellknown.HTTPConnectionManager,
				ConfigType: &listenerconfig.Filter_TypedConfig{
					TypedConfig: mustMarshalAny(&hcm.HttpConnectionManager{
						StatPrefix: fmt.Sprintf("http_listener_%d", port),
						RouteSpecifier: &hcm.HttpConnectionManager_Rds{
							Rds: &hcm.Rds{
								RouteConfigName: routeConfigName,
								ConfigSource: &coreconfig.ConfigSource{
									ConfigSourceSpecifier: &coreconfig.ConfigSource_Ads{
										Ads: &coreconfig.AggregatedConfigSource{},
									},
								},
							},
						},
						HttpFilters: []*hcm.HttpFilter{{
							Name: wellknown.Router,
							ConfigType: &hcm.HttpFilter_TypedConfig{
								TypedConfig: mustMarshalAny(&routerhttp.Router{}),
							},
						}},
					}),
				},
			}},
		}},
	}
}

func (c *XDSConfigCache) buildHTTPSListener(httpsConfig *types.HTTPSListenerConfig) *listenerconfig.Listener {
	// Build TLS context
	tlsContext := c.buildDownstreamTLSContext(httpsConfig)

	return &listenerconfig.Listener{
		Name: fmt.Sprintf("https_listener_%d", httpsConfig.Port),
		Address: &coreconfig.Address{
			Address: &coreconfig.Address_SocketAddress{
				SocketAddress: &coreconfig.SocketAddress{
					Protocol: coreconfig.SocketAddress_TCP,
					Address:  "0.0.0.0",
					PortSpecifier: &coreconfig.SocketAddress_PortValue{
						PortValue: httpsConfig.Port,
					},
				},
			},
		},
		FilterChains: []*listenerconfig.FilterChain{{
			FilterChainMatch: &listenerconfig.FilterChainMatch{
				ServerNames: httpsConfig.SNI,
			},
			TransportSocket: &coreconfig.TransportSocket{
				Name: "envoy.transport_sockets.tls",
				ConfigType: &coreconfig.TransportSocket_TypedConfig{
					TypedConfig: mustMarshalAny(tlsContext),
				},
			},
			Filters: []*listenerconfig.Filter{{
				Name: wellknown.HTTPConnectionManager,
				ConfigType: &listenerconfig.Filter_TypedConfig{
					TypedConfig: mustMarshalAny(&hcm.HttpConnectionManager{
						StatPrefix: fmt.Sprintf("https_listener_%d", httpsConfig.Port),
						RouteSpecifier: &hcm.HttpConnectionManager_Rds{
							Rds: &hcm.Rds{
								RouteConfigName: "default_route",
								ConfigSource: &coreconfig.ConfigSource{
									ConfigSourceSpecifier: &coreconfig.ConfigSource_Ads{
										Ads: &coreconfig.AggregatedConfigSource{},
									},
								},
							},
						},
						HttpFilters: []*hcm.HttpFilter{{
							Name: wellknown.Router,
							ConfigType: &hcm.HttpFilter_TypedConfig{
								TypedConfig: mustMarshalAny(&routerhttp.Router{}),
							},
						}},
					}),
				},
			}},
		}},
	}
}

func (c *XDSConfigCache) buildDownstreamTLSContext(httpsConfig *types.HTTPSListenerConfig) *tls.DownstreamTlsContext {
	cert, exists := c.certManager.GetCertificate(httpsConfig.CertificateRef)
	if !exists {
		// If certificate doesn't exist, use default certificate
		defaultCert, err := c.certManager.GenerateSelfSignedCert("default", []string{"localhost"})
		if err != nil {
			panic("failed to generate default certificate")
		}
		cert = defaultCert
	}

	// Convert certificate to PEM format
	certPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: cert.Certificate[0],
	}))

	keyPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(cert.PrivateKey.(*rsa.PrivateKey)),
	}))

	tlsContext := &tls.DownstreamTlsContext{
		CommonTlsContext: &tls.CommonTlsContext{
			TlsCertificates: []*tls.TlsCertificate{{
				CertificateChain: &coreconfig.DataSource{
					Specifier: &coreconfig.DataSource_InlineString{
						InlineString: certPEM,
					},
				},
				PrivateKey: &coreconfig.DataSource{
					Specifier: &coreconfig.DataSource_InlineString{
						InlineString: keyPEM,
					},
				},
			}},
		},
	}

	// Set TLS version
	if httpsConfig.TLSVersion != "" {
		var minVersion tls.TlsParameters_TlsProtocol
		var maxVersion tls.TlsParameters_TlsProtocol

		switch httpsConfig.TLSVersion {
		case "TLSv1.2":
			minVersion = tls.TlsParameters_TLSv1_2
			maxVersion = tls.TlsParameters_TLSv1_2
		case "TLSv1.3":
			minVersion = tls.TlsParameters_TLSv1_3
			maxVersion = tls.TlsParameters_TLSv1_3
		default:
			minVersion = tls.TlsParameters_TLS_AUTO
			maxVersion = tls.TlsParameters_TLS_AUTO
		}

		tlsContext.CommonTlsContext.TlsParams = &tls.TlsParameters{
			TlsMinimumProtocolVersion: minVersion,
			TlsMaximumProtocolVersion: maxVersion,
		}
	}

	// Set cipher suites
	if len(httpsConfig.CipherSuites) > 0 {
		tlsContext.CommonTlsContext.TlsParams.CipherSuites = httpsConfig.CipherSuites
	}

	// Whether client certificate authentication is required
	if httpsConfig.RequireClientCert {
		tlsContext.RequireClientCertificate = &wrapperspb.BoolValue{Value: true}
	}

	return tlsContext
}

func (c *XDSConfigCache) buildTCPListener(port uint32, clusterName string) *listenerconfig.Listener {
	return &listenerconfig.Listener{
		Name: fmt.Sprintf("tcp_listener_%d", port),
		Address: &coreconfig.Address{
			Address: &coreconfig.Address_SocketAddress{
				SocketAddress: &coreconfig.SocketAddress{
					Protocol: coreconfig.SocketAddress_TCP,
					Address:  "0.0.0.0",
					PortSpecifier: &coreconfig.SocketAddress_PortValue{
						PortValue: port,
					},
				},
			},
		},
		FilterChains: []*listenerconfig.FilterChain{{
			Filters: []*listenerconfig.Filter{{
				Name: wellknown.TCPProxy,
				ConfigType: &listenerconfig.Filter_TypedConfig{
					TypedConfig: mustMarshalAny(&tcp_proxy.TcpProxy{
						StatPrefix: "tcp_proxy",
						ClusterSpecifier: &tcp_proxy.TcpProxy_Cluster{
							Cluster: clusterName,
						},
					}),
				},
			}},
		}},
	}
}

func (c *XDSConfigCache) GetSnapshot(nodeID string) (cache.ResourceSnapshot, error) {
	return c.cache.GetSnapshot(nodeID)
}

func (c *XDSConfigCache) SetSnapshot(ctx context.Context, nodeID string, snapshot *cache.Snapshot) error {
	return c.cache.SetSnapshot(ctx, nodeID, snapshot)
}

// CreateDeltaWatch implementation
func (c *XDSConfigCache) CreateDeltaWatch(req *cache.DeltaRequest, state stream.StreamState, respChan chan cache.DeltaResponse) func() {
	return c.cache.CreateDeltaWatch(req, state, respChan)
}

// CreateWatch implementation
func (c *XDSConfigCache) CreateWatch(req *cache.Request, state stream.StreamState, respChan chan cache.Response) func() {
	return c.cache.CreateWatch(req, state, respChan)
}

// Fetch implementation
func (c *XDSConfigCache) Fetch(ctx context.Context, req *cache.Request) (cache.Response, error) {
	return c.cache.Fetch(ctx, req)
}

// mustMarshalAny saftly marshal protobuf message to [anypb.Any]
func mustMarshalAny(msg proto.Message) *anypb.Any {
	any, err := anypb.New(msg)
	if err != nil {
		panic(fmt.Sprintf("failed to marshal any: %v", err))
	}
	return any
}
