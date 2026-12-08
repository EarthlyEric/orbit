package place

import (
	"math"
	"time"
)

type Membership string

const (
	MembershipUnknown Membership = "unknown"
	MembershipInside  Membership = "inside"
	MembershipOutside Membership = "outside"
)

const (
	MinRadiusMeters       = 50
	MaxRadiusMeters       = 5000
	MaxTrustedAccuracyM   = 100.0
	MinHysteresisMeters   = 10.0
	MaxHysteresisMeters   = 50.0
	HysteresisRadiusRatio = 0.10
	MaxSampleAge          = 120 * time.Second
	MaxSampleGap          = 10 * time.Minute
)

type MembershipState struct {
	State         Membership
	Candidate     Membership
	CandidateHits int
	LastSampleAt  *time.Time
}

type MembershipDecision struct {
	State         Membership
	Candidate     Membership
	CandidateHits int
	LastSampleAt  time.Time
	Trusted       bool
	Transition    string
}

// AccuracyLimit returns the documented precision threshold for the Place radius.
func AccuracyLimit(radiusMeters int) float64 {
	return math.Min(float64(radiusMeters)/2, MaxTrustedAccuracyM)
}

// Hysteresis returns a radius-relative buffer bounded to a stable minimum/maximum.
func Hysteresis(radiusMeters int) float64 {
	return math.Max(MinHysteresisMeters, math.Min(float64(radiusMeters)*HysteresisRadiusRatio, MaxHysteresisMeters))
}

// AdvanceMembership requires two consecutive fresh, accurate samples before
// establishing an initial state or confirming an enter/exit transition.
func AdvanceMembership(
	previous MembershipState,
	distanceMeters float64,
	radiusMeters int,
	accuracyMeters float64,
	recordedAt, receivedAt time.Time,
) MembershipDecision {
	state := previous.State
	if state != MembershipInside && state != MembershipOutside {
		state = MembershipUnknown
	}
	lastSampleAt := recordedAt.UTC()
	decision := MembershipDecision{
		State:        state,
		Candidate:    MembershipUnknown,
		LastSampleAt: lastSampleAt,
	}
	if radiusMeters < MinRadiusMeters || radiusMeters > MaxRadiusMeters ||
		!finite(distanceMeters) || distanceMeters < 0 ||
		!finite(accuracyMeters) || accuracyMeters <= 0 ||
		accuracyMeters > AccuracyLimit(radiusMeters) ||
		recordedAt.After(receivedAt) ||
		receivedAt.Sub(recordedAt) > MaxSampleAge {
		return decision
	}
	decision.Trusted = true

	candidateHits := previous.CandidateHits
	candidate := previous.Candidate
	if candidate != MembershipInside && candidate != MembershipOutside {
		candidate = MembershipUnknown
		candidateHits = 0
	}
	if previous.LastSampleAt == nil ||
		!recordedAt.After(*previous.LastSampleAt) ||
		recordedAt.Sub(*previous.LastSampleAt) > MaxSampleGap {
		candidate = MembershipUnknown
		candidateHits = 0
	}

	target := MembershipUnknown
	switch state {
	case MembershipUnknown:
		if distanceMeters <= float64(radiusMeters) {
			target = MembershipInside
		} else {
			target = MembershipOutside
		}
	case MembershipOutside:
		if distanceMeters <= float64(radiusMeters)-Hysteresis(radiusMeters) {
			target = MembershipInside
		}
	case MembershipInside:
		if distanceMeters >= float64(radiusMeters)+Hysteresis(radiusMeters) {
			target = MembershipOutside
		}
	}
	if target == MembershipUnknown {
		decision.Candidate = MembershipUnknown
		decision.CandidateHits = 0
		return decision
	}
	if target == state {
		decision.Candidate = MembershipUnknown
		decision.CandidateHits = 0
		return decision
	}
	if candidate == target {
		candidateHits++
	} else {
		candidate = target
		candidateHits = 1
	}
	if candidateHits < 2 {
		decision.Candidate = candidate
		decision.CandidateHits = 1
		return decision
	}

	if state != MembershipUnknown {
		if target == MembershipInside {
			decision.Transition = "entered"
		} else {
			decision.Transition = "exited"
		}
	}
	decision.State = target
	return decision
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
