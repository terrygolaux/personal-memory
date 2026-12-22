// Package buildinfo reports metadata of the running binary, never of a checkout
// or container inspected at request time.
package buildinfo

import (
	"runtime/debug"
	"strconv"
	"time"
)

const Name = "personal-memory"
const Version = "0.33.0"

// Container builds exclude .git and supply these through linker flags.
// Empty values let ordinary Go builds use their embedded VCS metadata.
var revision string
var modified string
var builtAt string

type Info struct {
	BuiltAt  string `json:"built_at" jsonschema:"UTC build timestamp (RFC3339), or unknown when not injected at build time."`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Revision string `json:"revision" jsonschema:"Git revision of the running binary, or unknown when unavailable. A revision does not identify uncommitted changes."`
	Modified *bool  `json:"modified,omitempty" jsonschema:"Whether the source had uncommitted changes at build time. Omitted when unknown."`
}

func Current() Info {
	b, _ := debug.ReadBuildInfo()
	return fromBuild(b, revision, modified, builtAt)
}

func fromBuild(b *debug.BuildInfo, ref, dirty, stamp string) Info {
	if b != nil {
		for _, setting := range b.Settings {
			switch setting.Key {
			case "vcs.revision":
				if ref == "" {
					ref = setting.Value
				}
			case "vcs.modified":
				if dirty == "" {
					dirty = setting.Value
				}
			}
		}
	}
	if ref == "" {
		ref = "unknown"
	}
	out := Info{Name: Name, Version: Version, Revision: ref, BuiltAt: "unknown"}
	if t, err := time.Parse(time.RFC3339, stamp); err == nil {
		out.BuiltAt = t.UTC().Format(time.RFC3339)
	}
	if value, err := strconv.ParseBool(dirty); err == nil {
		out.Modified = &value
	}
	return out
}
