package types

type Service struct {
	Name      string            `json:"name"`
	Addresses []string          `json:"addresses"`
	Port      uint32            `json:"port"`
	Protocol  string            `json:"protocol"` // http, https, tcp
	Metadata  map[string]string `json:"metadata"`
}

type CertificateConfig struct {
	Name        string `json:"name"`
	Certificate string `json:"certificate"` // PEM format
	PrivateKey  string `json:"private_key"` // PEM format
	CA          string `json:"ca"`          // Optional CA certificate
}

type XDSConfig struct {
	Services      []Service           `json:"services"`
	Certificates  []CertificateConfig `json:"certificates"`
	Clusters      []ClusterConfig
	Routes        []RouteConfig
	HTTPSListener *HTTPSListenerConfig `json:"https_listener,omitempty"`
}

type HTTPSListenerConfig struct {
	Port              uint32   `json:"port"`
	CertificateRef    string   `json:"certificate_ref"`
	SNI               []string `json:"sni"`
	TLSVersion        string   `json:"tls_version"` // TLSv1.2, TLSv1.3
	CipherSuites      []string `json:"cipher_suites"`
	RequireClientCert bool     `json:"require_client_cert"`
}

type ClusterConfig struct {
	Name      string
	Endpoints []Endpoint
	Protocol  string // http, https, tcp
}

type Endpoint struct {
	Address  string
	Port     uint32
	Protocol string
}

type RouteConfig struct {
	Name      string
	MatchPath string
	Cluster   string
	Headers   map[string]string
}
