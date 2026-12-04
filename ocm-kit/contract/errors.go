package contract

import "errors"

var (
	// ErrNotFound indicates that neither component contract label is present.
	ErrNotFound = errors.New("component contract label not found")
	// ErrUnsupportedLabelVersion indicates an unsupported label schema version.
	ErrUnsupportedLabelVersion = errors.New("unsupported component contract label version")
	// ErrProbeNotApplicable indicates a requirement kind the probe does not handle.
	ErrProbeNotApplicable = errors.New("probe does not evaluate this requirement kind")
	// ErrInvalidLabelValue indicates a value that does not decode as a strict section object.
	ErrInvalidLabelValue = errors.New("invalid component contract label value")
	// ErrNilContract indicates that a contract was required but not supplied.
	ErrNilContract = errors.New("contract must not be nil")
	// ErrDuplicateLabel indicates more than one component contract label with the same name.
	ErrDuplicateLabel = errors.New("duplicate component contract label")
	// ErrUnsignedContract indicates missing signing coverage, not a signature verification failure.
	ErrUnsignedContract = errors.New("component contract label must set signing: true")
	// ErrNoProbes indicates that verification was requested without probes.
	ErrNoProbes = errors.New("at least one probe is required")
	// ErrNilProbe indicates a nil entry in the supplied probes.
	ErrNilProbe = errors.New("probe must not be nil")
	// ErrProviderReferenceRequired indicates a provider without a component reference.
	ErrProviderReferenceRequired = errors.New("catalog provider reference must not be empty")
	// ErrInvalidRequirementDetail indicates details inconsistent with the requirement kind.
	ErrInvalidRequirementDetail = errors.New("unexpected requirement detail")
)
