package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestBuildProvenance(t *testing.T) {
	embedded := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "embedded-revision"},
		{Key: "vcs.modified", Value: "true"},
	}}
	for _, tc := range []struct {
		name, ref, dirty, wantRef string
		build                     *debug.BuildInfo
		wantModified              *bool
	}{
		{name: "ordinary Go build", build: embedded, wantRef: "embedded-revision", wantModified: boolValue(true)},
		{name: "container provenance overrides embedded metadata", build: embedded, ref: "image-revision", dirty: "false", wantRef: "image-revision", wantModified: boolValue(false)},
		{name: "no VCS data is unknown", wantRef: "unknown"},
		{name: "explicit unknown must not fall back to another revision", build: embedded, ref: "unknown", dirty: "unknown", wantRef: "unknown"},
		{name: "revision without source state", ref: "image-revision", wantRef: "image-revision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := fromBuild(tc.build, tc.ref, tc.dirty, "")
			if got.Name != Name || got.Version != Version || got.Revision != tc.wantRef {
				t.Fatalf("incorrect provenance: %+v", got)
			}
			if (got.Modified == nil) != (tc.wantModified == nil) || (got.Modified != nil && *got.Modified != *tc.wantModified) {
				t.Fatalf("incorrect source state: %+v", got)
			}
		})
	}
}

func boolValue(v bool) *bool { return &v }

func TestBuildTimestamp(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"", "unknown"}, {"invalid", "unknown"},
		{"2026-10-13T21:30:00+02:00", "2026-10-13T19:30:00Z"},
	} {
		if got := fromBuild(nil, "", "", tc.input).BuiltAt; got != tc.want {
			t.Fatalf("%q: got %q want %q", tc.input, got, tc.want)
		}
	}
}
