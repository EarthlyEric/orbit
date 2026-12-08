package buildinfo

import "testing"

const sha = "0123456789abcdef0123456789abcdef01234567"

func TestDisplayVersion(t *testing.T) {
	cases := []struct {
		info Info
		want string
	}{
		{Info{ChannelRelease, "0.4.0", sha}, "0.4.0-release"},
		{Info{ChannelNightly, "0.4.0", sha}, "0.4.0-nightly-0123456"},
		{Info{ChannelDebug, "0.4.0", ""}, "0.4.0-debug"},
	}
	for _, tc := range cases {
		if err := tc.info.Validate(); err != nil {
			t.Fatalf("%+v: unexpected validation error %v", tc.info, err)
		}
		if got := tc.info.DisplayVersion(); got != tc.want {
			t.Fatalf("DisplayVersion() = %q, want %q", got, tc.want)
		}
	}
}

func TestValidateRejectsMalformedStamps(t *testing.T) {
	for _, info := range []Info{
		{ChannelRelease, "0.4.0", ""},
		{ChannelNightly, "0.4.0", "0123456"},
		{ChannelNightly, "0.4.0", "0123456789ABCDEF0123456789ABCDEF01234567"},
		{ChannelRelease, "v0.4.0", sha},
		{ChannelRelease, "0.4", sha},
		{"beta", "0.4.0", sha},
		{ChannelDebug, "0.4.0", "not-a-sha"},
	} {
		if info.Validate() == nil {
			t.Fatalf("%+v: expected validation error", info)
		}
	}
}

func TestDebugNeverAdvertisesCommit(t *testing.T) {
	if got := (Info{ChannelDebug, "0.4.0", sha}).AdvertisedCommit(); got != "" {
		t.Fatalf("debug advertised commit %q", got)
	}
	if got := (Info{ChannelNightly, "0.4.0", sha}).AdvertisedCommit(); got != sha {
		t.Fatalf("nightly advertised commit %q", got)
	}
}
