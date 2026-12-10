// Package components implements a contract probe that matches component claims.
package components

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/open-component-model/community/ocm-kit/contract"
)

// ErrProviderReferenceRequired indicates a provider without a component reference.
var ErrProviderReferenceRequired = errors.New("catalog provider reference must not be empty")

// Candidate associates a component reference with its contract.
type Candidate struct {
	Ref      string                      `json:"ref"`
	Contract *contract.ComponentContract `json:"contract"`
}

// Probe matches API and feature requirements against component claims.
// It does not inspect a live cluster.
type Probe struct {
	candidates []Candidate
}

// NewProbe validates the provider contracts before creating the probe.
func NewProbe(candidates []Candidate) (*Probe, error) {
	for _, candidate := range candidates {
		if candidate.Ref == "" {
			return nil, ErrProviderReferenceRequired
		}
		if err := candidate.Contract.Validate(); err != nil {
			return nil, fmt.Errorf("provider %q: %w", candidate.Ref, err)
		}
	}
	return &Probe{candidates: slices.Clone(candidates)}, nil
}

func (p *Probe) Satisfy(ctx context.Context, req contract.Requirement) (bool, any, error) {
	if err := ctx.Err(); err != nil {
		return false, nil, err
	}
	switch req.Kind {
	case contract.API:
		api, err := req.DetailAs[contract.APIRequirement]()
		if err != nil {
			return false, nil, err
		}
		return p.satisfyAPIRequirement(api)
	case contract.Feature:
		feature, err := req.DetailAs[contract.FeatureRequirement]()
		if err != nil {
			return false, nil, err
		}
		return p.satisfyFeatureRequirement(feature)
	default:
		return false, nil, contract.ErrProbeNotApplicable
	}
}

func (p *Probe) satisfyFeatureRequirement(feature contract.FeatureRequirement) (bool, []string, error) {
	result := []string{}
	for _, candidate := range p.candidates {
		for _, declaration := range candidate.Contract.Provides.Features {
			if declaration.Capability == feature.Capability && !slices.Contains(result, candidate.Ref) {
				result = append(result, candidate.Ref)
			}
		}
	}

	if len(result) > 0 {
		return true, result, nil
	}

	return false, nil, nil
}

func (p *Probe) satisfyAPIRequirement(api contract.APIRequirement) (bool, []string, error) {
	result := []string{}
	for _, candidate := range p.candidates {
		for _, declaration := range candidate.Contract.Provides.APIs {
			if declaration.Group != api.Group || declaration.Kind != api.Kind {
				continue
			}
			for _, version := range api.Versions {
				if slices.Contains(declaration.Versions, version) && !slices.Contains(result, candidate.Ref) {
					result = append(result, candidate.Ref)
				}
			}
		}
	}

	if len(result) > 0 {
		return true, result, nil
	}

	return false, nil, nil
}
