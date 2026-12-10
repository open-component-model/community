package contract

import (
	"strings"
)

const (
	RequiresLabelName = "ext.ocm.software/component-contract.requires"
	ProvidesLabelName = "ext.ocm.software/component-contract.provides"
	labelVersion      = "v1"
)

type ComponentContract struct {
	Requires Requires `json:"requires,omitzero"`
	Provides Provides `json:"provides,omitzero"`
}

type Requires struct {
	APIs     []APIRequirement     `json:"apis,omitempty" validate:"dive"`
	Features []FeatureRequirement `json:"features,omitempty" validate:"dive"`
}

type Provides struct {
	APIs     []APIDeclaration     `json:"apis,omitempty" validate:"dive"`
	Features []FeatureDeclaration `json:"features,omitempty" validate:"dive"`
}

type APIRequirement struct {
	Group    string   `json:"group"`
	Kind     string   `json:"kind" validate:"required,notblank"`
	Versions []string `json:"versions" validate:"required,min=1,dive,required,notblank"`
}

func (a APIRequirement) String() string {
	group := a.Group
	if group == "" {
		group = "core"
	}
	return group + "/" + a.Kind + " versions=" + strings.Join(a.Versions, "|")
}

type APIDeclaration = APIRequirement

type FeatureRequirement struct {
	Capability string `json:"capability" validate:"required,notblank"`
	Hint       string `json:"hint,omitempty"`
}

func (r FeatureRequirement) String() string { return "capability=" + r.Capability }

type FeatureDeclaration = FeatureRequirement
