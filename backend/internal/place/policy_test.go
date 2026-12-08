package place

import (
	"testing"
	"time"
)

func TestAdvanceMembershipEstablishesBaselineWithoutNotification(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	first := AdvanceMembership(MembershipState{}, 20, 100, 30, now, now)
	if !first.Trusted || first.State != MembershipUnknown ||
		first.Candidate != MembershipInside || first.CandidateHits != 1 ||
		first.Transition != "" {
		t.Fatalf("first sample should only start candidate: %+v", first)
	}
	last := first.LastSampleAt
	second := AdvanceMembership(MembershipState{
		State: first.State, Candidate: first.Candidate,
		CandidateHits: first.CandidateHits, LastSampleAt: &last,
	}, 22, 100, 30, now.Add(time.Minute), now.Add(time.Minute))
	if second.State != MembershipInside || second.Transition != "" {
		t.Fatalf("second sample should establish a silent baseline: %+v", second)
	}
}

func TestAdvanceMembershipUsesHysteresisAndTwoTrustedSamples(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	state := MembershipState{State: MembershipOutside}
	insideAt := 89.0 // 100m radius with 10m hysteresis.
	first := AdvanceMembership(state, insideAt, 100, 40, now, now)
	if first.State != MembershipOutside || first.CandidateHits != 1 || first.Transition != "" {
		t.Fatalf("one inside sample must not enter: %+v", first)
	}
	last := first.LastSampleAt
	second := AdvanceMembership(MembershipState{
		State: first.State, Candidate: first.Candidate,
		CandidateHits: first.CandidateHits, LastSampleAt: &last,
	}, insideAt, 100, 40, now.Add(time.Minute), now.Add(time.Minute))
	if second.State != MembershipInside || second.Transition != "entered" {
		t.Fatalf("two inside samples should enter: %+v", second)
	}

	// GPS drift inside the 20m hysteresis band must not spuriously exit.
	drift := AdvanceMembership(MembershipState{State: MembershipInside}, 109, 100, 40, now.Add(2*time.Minute), now.Add(2*time.Minute))
	if drift.State != MembershipInside || drift.Transition != "" || drift.CandidateHits != 0 {
		t.Fatalf("boundary drift changed membership: %+v", drift)
	}
}

func TestAdvanceMembershipRequiresReliableFreshSamplesAndResetsCandidate(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	first := AdvanceMembership(MembershipState{State: MembershipOutside}, 50, 100, 30, now, now)
	last := first.LastSampleAt
	poor := AdvanceMembership(MembershipState{
		State: first.State, Candidate: first.Candidate,
		CandidateHits: first.CandidateHits, LastSampleAt: &last,
	}, 50, 100, 60, now.Add(time.Minute), now.Add(time.Minute))
	if poor.Trusted || poor.State != MembershipOutside || poor.CandidateHits != 0 {
		t.Fatalf("poor-accuracy sample must reset transition: %+v", poor)
	}
	stale := AdvanceMembership(MembershipState{State: MembershipOutside}, 50, 100, 30, now, now.Add(MaxSampleAge+time.Nanosecond))
	if stale.Trusted || stale.State != MembershipOutside || stale.Transition != "" {
		t.Fatalf("delayed sample must not change membership: %+v", stale)
	}
}

func TestHysteresisAndAccuracyBounds(t *testing.T) {
	tests := []struct {
		radius int
		hyst   float64
		limit  float64
	}{
		{radius: 50, hyst: 10, limit: 25},
		{radius: 100, hyst: 10, limit: 50},
		{radius: 1000, hyst: 50, limit: 100},
	}
	for _, tt := range tests {
		if got := Hysteresis(tt.radius); got != tt.hyst {
			t.Errorf("Hysteresis(%d)=%v, want %v", tt.radius, got, tt.hyst)
		}
		if got := AccuracyLimit(tt.radius); got != tt.limit {
			t.Errorf("AccuracyLimit(%d)=%v, want %v", tt.radius, got, tt.limit)
		}
	}
}
