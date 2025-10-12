// https://github.com/knative-extensions/net-kourier/blob/v0.46.5/pkg/envoy/api/weighted_cluster.go
package envoy

import (
	route "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// NewWeightedCluster creates a new WeightedCluster.
func NewWeightedCluster(name string, trafficPerc uint32, headers map[string]string) *route.WeightedCluster_ClusterWeight {
	return &route.WeightedCluster_ClusterWeight{
		Name:                name,
		Weight:              wrapperspb.UInt32(trafficPerc),
		RequestHeadersToAdd: headersToAdd(headers),
	}
}
