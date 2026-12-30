package node

import "strings"

// FeatureHasAddress marks types that declare a human-readable address
// property.
const FeatureHasAddress = "has_address"

// ReferenceDirectProperty resolves nodes from the property named by
// ReferenceConfig.Property.
const ReferenceDirectProperty ReferenceStrategy = "direct_property"

// IsDirectAddress reports whether the reference is a direct property
// address.
//
// The direct property strategy selects this mode.
//
//	"direct_property"
func (r ReferenceConfig) IsDirectAddress() bool {
	return r.Strategy == ReferenceDirectProperty
}

// DirectAddressProperty returns the property that should be materialized
// into the address index.
//
// A direct property name loses surrounding spaces.
//
//	"slug"
func (r ReferenceConfig) DirectAddressProperty() string {
	if !r.IsDirectAddress() {
		return ""
	}

	return strings.TrimSpace(r.Property)
}
