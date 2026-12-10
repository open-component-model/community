package contract

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type probeFunc func(context.Context, Requirement) (bool, any, error)

func (f probeFunc) Satisfy(ctx context.Context, req Requirement) (bool, any, error) {
	return f(ctx, req)
}

func TestVerifyOutcomes(t *testing.T) {
	c := &ComponentContract{Requires: Requires{Features: []FeatureRequirement{{Capability: "example.org/service"}}}}
	probeErr := errors.New("permission denied")
	firstEvidence := []string{"example.org/service-a", "example.org/service-b"}
	failed := probeFunc(func(context.Context, Requirement) (bool, any, error) {
		return false, nil, probeErr
	})
	negative := probeFunc(func(context.Context, Requirement) (bool, any, error) {
		return false, nil, nil
	})
	positive := probeFunc(func(context.Context, Requirement) (bool, any, error) {
		return true, firstEvidence, nil
	})
	inapplicable := probeFunc(func(context.Context, Requirement) (bool, any, error) {
		return false, nil, ErrProbeNotApplicable
	})
	second := probeFunc(func(context.Context, Requirement) (bool, any, error) {
		return true, []string{"example.org/service-c"}, nil
	})
	type counts struct{ satisfied, missing, unverified, failed int }
	for _, tc := range []struct {
		name   string
		probes []Probe
		want   counts
	}{
		{"missing takes precedence over errors", []Probe{failed, negative}, counts{missing: 1}},
		{"probe error", []Probe{inapplicable, failed}, counts{failed: 1}},
		{"unverified", []Probe{inapplicable}, counts{unverified: 1}},
		{"first match takes precedence over earlier failures", []Probe{failed, negative, positive, second}, counts{satisfied: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Verify(t.Context(), c, tc.probes...)
			require.NoError(t, err)
			require.Equal(t, tc.want, counts{
				satisfied:  len(result.Satisfied),
				missing:    len(result.Missing),
				unverified: len(result.Unverified),
				failed:     len(result.Errors),
			})
			if tc.want.satisfied != 0 {
				require.Equal(t, firstEvidence, result.Satisfied[0].Source)
				require.Contains(t, result.String(), "[example.org/service-a example.org/service-b]")
			}
			if tc.want.failed != 0 {
				require.ErrorIs(t, result.Errors[0].Err, probeErr)
			}
		})
	}

	t.Run("success without evidence", func(t *testing.T) {
		probe := probeFunc(func(context.Context, Requirement) (bool, any, error) {
			return true, nil, nil
		})
		result, err := Verify(t.Context(), c, probe)
		require.NoError(t, err)
		require.Len(t, result.Satisfied, 1)
		require.Nil(t, result.Satisfied[0].Source)
		require.Contains(t, result.String(), "[OK] features capability=example.org/service\n")
		data, err := json.Marshal(result)
		require.NoError(t, err)
		require.Contains(t, string(data), `"source":null`)
	})

	t.Run("success with non-serializable evidence", func(t *testing.T) {
		evidence := make(chan int)
		probe := probeFunc(func(context.Context, Requirement) (bool, any, error) {
			return true, evidence, nil
		})
		result, err := Verify(t.Context(), c, probe)
		require.NoError(t, err)
		require.Len(t, result.Satisfied, 1)
		require.Equal(t, evidence, result.Satisfied[0].Source)
		_, err = json.Marshal(result)
		var unsupported *json.UnsupportedTypeError
		require.ErrorAs(t, err, &unsupported)
	})

	cancelled := probeFunc(func(context.Context, Requirement) (bool, any, error) {
		t.Error("probe called after cancellation") // should not reach
		return false, nil, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Verify(ctx, c, cancelled)
	require.ErrorIs(t, err, context.Canceled)
}
