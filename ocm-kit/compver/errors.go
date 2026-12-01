package compver

import "errors"

var (
	// ErrInvalidReference indicates an invalid component or repository reference.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrVersionRequired indicates a component reference without a version.
	ErrVersionRequired = errors.New("component reference must include a version")
	// ErrDigestPinnedReference indicates an unsupported digest-pinned component reference.
	ErrDigestPinnedReference = errors.New("digest-pinned component references are not supported")
	// ErrResourceLookup indicates failure to resolve a local resource.
	ErrResourceLookup = errors.New("failed to get local resource")
	// ErrResourceRead indicates failure to read a resolved resource's content.
	ErrResourceRead = errors.New("failed to read resource")
)
