package server

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"net"
	"time"

	clusterservice "github.com/envoyproxy/go-control-plane/envoy/service/cluster/v3"
	discoveryservice "github.com/envoyproxy/go-control-plane/envoy/service/discovery/v3"
	endpointservice "github.com/envoyproxy/go-control-plane/envoy/service/endpoint/v3"
	listenerservice "github.com/envoyproxy/go-control-plane/envoy/service/listener/v3"
	routeservice "github.com/envoyproxy/go-control-plane/envoy/service/route/v3"
	"github.com/envoyproxy/go-control-plane/pkg/server/v3"
	"github.com/envoyproxy/go-control-plane/pkg/test/v3"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	lcache "xds-server/pkg/cache"
	"xds-server/pkg/cert"
	"xds-server/pkg/types"
)

type XDSServer struct {
	configCache *lcache.XDSConfigCache
	server      server.Server
	grpcServer  *grpc.Server
	certManager *cert.CertificateManager
}

func NewXDSServer() *XDSServer {
	configCache := lcache.NewXDSConfigCache()

	server := server.NewServer(
		context.Background(),
		configCache,
		&test.Callbacks{Debug: true},
	)

	return &XDSServer{
		configCache: configCache,
		server:      server,
		grpcServer:  grpc.NewServer(),
		certManager: cert.NewCertificateManager(),
	}
}

func (s *XDSServer) Start(address string) error {
	lis, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("failed to listen: %v", err)
	}

	// Register xDS services
	clusterservice.RegisterClusterDiscoveryServiceServer(s.grpcServer, s.server)
	endpointservice.RegisterEndpointDiscoveryServiceServer(s.grpcServer, s.server)
	listenerservice.RegisterListenerDiscoveryServiceServer(s.grpcServer, s.server)
	routeservice.RegisterRouteDiscoveryServiceServer(s.grpcServer, s.server)
	discoveryservice.RegisterAggregatedDiscoveryServiceServer(s.grpcServer, s.server)

	log.Printf("xDS server starting on %s", address)
	return s.grpcServer.Serve(lis)
}

// StartTLS starts xDS server with TLS
func (s *XDSServer) StartTLS(address string, certFile, keyFile string) error {
	// Load TLS certificates
	creds, err := credentials.NewServerTLSFromFile(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("failed to load TLS credentials: %v", err)
	}

	// Create gRPC server with TLS
	s.grpcServer = grpc.NewServer(grpc.Creds(creds))

	lis, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("failed to listen: %v", err)
	}

	// Register xDS services
	clusterservice.RegisterClusterDiscoveryServiceServer(s.grpcServer, s.server)
	endpointservice.RegisterEndpointDiscoveryServiceServer(s.grpcServer, s.server)
	listenerservice.RegisterListenerDiscoveryServiceServer(s.grpcServer, s.server)
	routeservice.RegisterRouteDiscoveryServiceServer(s.grpcServer, s.server)
	discoveryservice.RegisterAggregatedDiscoveryServiceServer(s.grpcServer, s.server)

	log.Printf("xDS server with TLS starting on %s", address)
	return s.grpcServer.Serve(lis)
}

func (s *XDSServer) Stop() {
	s.grpcServer.GracefulStop()
}

func (s *XDSServer) UpdateNodeConfig(nodeID string, config types.XDSConfig) error {
	return s.configCache.UpdateConfig(nodeID, config)
}

func (s *XDSServer) WatchNode(nodeID string) {
	log.Printf("Starting configuration monitoring for node: %s", nodeID)

	// Provide initial configuration immediately
	s.updateNodeConfiguration(nodeID)

	go func() {
		for {
			// Simulate dynamic configuration updates
			time.Sleep(30 * time.Second)

			log.Printf("Updating configuration for node: %s", nodeID)
			s.updateNodeConfiguration(nodeID)
		}
	}()
}

func (s *XDSServer) updateNodeConfiguration(nodeID string) {
	log.Printf("Generating configuration for node: %s", nodeID)

	// Generate self-signed certificate
	cert, err := s.certManager.GenerateSelfSignedCert("localhost", []string{"localhost", "127.0.0.1"})
	if err != nil {
		log.Printf("Failed to generate certificate: %v", err)
		return
	}

	// Certificate in PEM format
	certPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: cert.Certificate[0],
	}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(cert.PrivateKey.(*rsa.PrivateKey)),
	}))

	config := types.XDSConfig{
		Services: []types.Service{
			{
				Name:      "http_server",
				Addresses: []string{"host.docker.internal"},
				Port:      8000, // python3 -m http.server 8000
				Protocol:  "http",
				Metadata: map[string]string{
					"version": "v1.0",
				},
			},
			{
				Name:      "https_service",
				Addresses: []string{"host.docker.internal"},
				Port:      8443,
				Protocol:  "https",
				Metadata:  map[string]string{"version": "v1.1"},
			},
		},
		Certificates: []types.CertificateConfig{
			{
				Name:        "default_cert",
				Certificate: certPEM,
				PrivateKey:  keyPEM,
			},
		},
		HTTPSListener: &types.HTTPSListenerConfig{
			Port:              8443,
			CertificateRef:    "default_cert",
			SNI:               []string{"localhost", "127.0.0.1"},
			TLSVersion:        "TLSv1.2",
			RequireClientCert: false,
		},
	}

	if err := s.UpdateNodeConfig(nodeID, config); err != nil {
		log.Printf("Failed to update config for node %s: %v", nodeID, err)
	} else {
		log.Printf("Successfully updated configuration for node: %s", nodeID)
	}
}
