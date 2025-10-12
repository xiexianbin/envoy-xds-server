// https://github.com/knative-extensions/net-kourier/blob/v0.46.5/pkg/envoy/api/headers.go
package envoy

import (
	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
)

// headersToAdd generates a list of HeaderValueOption from a map of headers.
func headersToAdd(headers map[string]string) []*core.HeaderValueOption {
	if len(headers) == 0 {
		return nil
	}

	res := make([]*core.HeaderValueOption, 0, len(headers))
	for headerName, headerVal := range headers {
		res = append(res, &core.HeaderValueOption{
			Header: &core.HeaderValue{
				Key:   headerName,
				Value: headerVal,
			},
			// In Knative Serving, headers are set instead of appended.
			// Ref: https://github.com/knative/serving/pull/6366
			AppendAction: core.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD,
		})
	}

	return res
}
