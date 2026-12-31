package uptime

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestApplyNeedsThreeFailuresBeforeDown(t *testing.T) {
	r := DefaultRules
	s := State{Status: StatusUp}

	d := r.Apply(s, false)
	assert.Equal(t, State{Status: StatusUp, Failures: 1}, d.State)
	assert.Equal(t, TransitionNone, d.Transition)
	assert.True(t, d.Recheck, "a first failure is rechecked soon")

	d = r.Apply(d.State, false)
	assert.Equal(t, StatusUp, d.State.Status)
	assert.True(t, d.Recheck)

	d = r.Apply(d.State, false)
	assert.Equal(t, State{Status: StatusDown, Failures: 3}, d.State)
	assert.Equal(t, TransitionDown, d.Transition)
	assert.False(t, d.Recheck, "once down, the regular interval applies")

	d = r.Apply(d.State, false)
	assert.Equal(t, TransitionNone, d.Transition, "a down shop does not open a second incident")
	assert.Equal(t, int32(4), d.State.Failures)
}

func TestApplySuccessResetsFailures(t *testing.T) {
	d := DefaultRules.Apply(State{Status: StatusUp, Failures: 2}, true)
	assert.Equal(t, State{Status: StatusUp, Successes: 1}, d.State)
	assert.Equal(t, TransitionNone, d.Transition)
	assert.False(t, d.Recheck)
}

func TestApplyRecoveryNeedsTwoSuccesses(t *testing.T) {
	r := DefaultRules
	d := r.Apply(State{Status: StatusDown, Failures: 5}, true)
	assert.Equal(t, State{Status: StatusDown, Successes: 1}, d.State)
	assert.True(t, d.Recheck, "a first success while down is confirmed soon")

	d = r.Apply(d.State, true)
	assert.Equal(t, StatusUp, d.State.Status)
	assert.Equal(t, TransitionUp, d.Transition)

	// A failure in between starts the recovery over.
	d = r.Apply(State{Status: StatusDown, Successes: 1}, false)
	assert.Equal(t, State{Status: StatusDown, Failures: 1}, d.State)
}

func TestApplyFromUnknown(t *testing.T) {
	d := DefaultRules.Apply(State{Status: StatusUnknown}, true)
	assert.Equal(t, StatusUp, d.State.Status)
	assert.Equal(t, TransitionNone, d.Transition, "the first success opens and closes nothing")

	d = DefaultRules.Apply(State{}, false)
	assert.Equal(t, StatusUnknown, d.State.Status)
	assert.True(t, d.Recheck)
}
