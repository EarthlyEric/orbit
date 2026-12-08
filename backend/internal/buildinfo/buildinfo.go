// Package buildinfo carries the build identity stamped in by the release/nightly pipelines
// (ADR 0028). Values are injected with -ldflags "-X"; an unstamped build is a local debug build.
package buildinfo

import (
	"errors"
	"regexp"
)

// Channels a build can belong to. Only release and nightly builds carry a commit.
const (
	ChannelRelease = "release"
	ChannelNightly = "nightly"
	ChannelDebug   = "debug"
)

// Set via -ldflags "-X example.com/orbit/backend/internal/buildinfo.<Name>=<value>".
var (
	Channel     = ChannelDebug
	BaseVersion = "0.0.0"
	Commit      = ""
)

var (
	semverPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Info is the immutable identity of one build.
type Info struct {
	Channel     string
	BaseVersion string
	Commit      string
}

// Current returns the identity stamped into this binary.
func Current() Info { return Info{Channel: Channel, BaseVersion: BaseVersion, Commit: Commit} }

// Validate rejects a malformed stamp so a mislabelled binary fails closed at startup.
func (i Info) Validate() error {
	if !semverPattern.MatchString(i.BaseVersion) {
		return errors.New("build base version must be MAJOR.MINOR.PATCH")
	}
	switch i.Channel {
	case ChannelRelease, ChannelNightly:
		if !commitPattern.MatchString(i.Commit) {
			return errors.New("release and nightly builds require a full lowercase commit SHA")
		}
	case ChannelDebug:
		if i.Commit != "" && !commitPattern.MatchString(i.Commit) {
			return errors.New("debug build commit must be empty or a full lowercase commit SHA")
		}
	default:
		return errors.New("build channel must be release, nightly or debug")
	}
	return nil
}

// DisplayVersion is the user-facing version, e.g. 0.4.0-release, 0.4.0-nightly-1a2b3c4, 0.4.0-debug.
func (i Info) DisplayVersion() string {
	switch i.Channel {
	case ChannelRelease:
		return i.BaseVersion + "-release"
	case ChannelNightly:
		short := i.Commit
		if len(short) > 7 {
			short = short[:7]
		}
		return i.BaseVersion + "-nightly-" + short
	default:
		return i.BaseVersion + "-debug"
	}
}

// AdvertisedCommit is the commit published in discovery; debug builds never advertise one.
func (i Info) AdvertisedCommit() string {
	if i.Channel == ChannelDebug {
		return ""
	}
	return i.Commit
}
