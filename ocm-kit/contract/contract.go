// Package contract discovers and evaluates declarative OCM component contracts.
package contract

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"

	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
)

// GetContract assembles the contract from the signable requires and provides
// labels on desc. It does not verify component signatures.
func GetContract(desc *descriptor.Descriptor) (*ComponentContract, error) {
	if desc == nil {
		return nil, errors.New("component descriptor must not be nil")
	}
	var requires, provides *descriptor.Label
	for i := range desc.Component.Labels {
		label := &desc.Component.Labels[i]
		switch label.Name {
		case RequiresLabelName:
			if requires != nil {
				return nil, fmt.Errorf("%w: %q", ErrDuplicateLabel, label.Name)
			}
			requires = label
		case ProvidesLabelName:
			if provides != nil {
				return nil, fmt.Errorf("%w: %q", ErrDuplicateLabel, label.Name)
			}
			provides = label
		}
	}
	if requires == nil && provides == nil {
		return nil, ErrNotFound
	}

	var c ComponentContract
	if requires != nil {
		if err := decodeLabel(requires, &c.Requires); err != nil {
			return nil, err
		}
	}
	if provides != nil {
		if err := decodeLabel(provides, &c.Provides); err != nil {
			return nil, err
		}
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func decodeLabel(label *descriptor.Label, dst any) error {
	if label.Version != labelVersion && label.Version != "" {
		return fmt.Errorf("%w: %q has version %q, support %q", ErrUnsupportedLabelVersion, label.Name, label.Version, labelVersion)
	}
	if !label.Signing {
		return fmt.Errorf("%w: %q", ErrUnsignedContract, label.Name)
	}
	value := bytes.TrimSpace(label.Value)
	if len(value) == 0 || value[0] != '{' {
		return fmt.Errorf("%w: %q value must be an object", ErrInvalidLabelValue, label.Name)
	}
	if err := json.Unmarshal(value, dst, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%w: %q: %w", ErrInvalidLabelValue, label.Name, err)
	}
	return nil
}
