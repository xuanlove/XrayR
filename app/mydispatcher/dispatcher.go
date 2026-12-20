// Package mydispatcher Package dispatcher implement the rate limiter and the online device counter
package mydispatcher

//go:generate go run github.com/xtls/xray-core/common/errors/errorgen

import "github.com/xtls/xray-core/features/routing"

// Type returns the feature type token used to register this dispatcher.
//
// It intentionally returns routing.DispatcherType() so that XrayR's dispatcher
// REPLACES the official one: every proxy resolves its dispatcher through
// routing.DispatcherType(), and xray-core performs no concrete type assertion
// on the dispatcher feature (verified against v26.9.30). Registering under a
// private token would leave the official dispatcher in charge of the traffic
// and silently disable XrayR's rate limiting, device limiting and audit rules.
//
// Consumers should access it with server.GetFeature(mydispatcher.Type()).
func Type() interface{} {
	return routing.DispatcherType()
}
