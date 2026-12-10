package main

import "runtime/debug"

// buildInfo returns version, commit and build date. Values set with -ldflags
// win; for a plain `go install` the Go toolchain's embedded build info fills
// the gaps.
func buildInfo() (v, c, d string) {
	v, c, d = version, commit, date
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	if v == "dev" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		v = bi.Main.Version
	}
	for _, s := range bi.Settings {
		switch {
		case s.Key == "vcs.revision" && c == "none" && s.Value != "":
			c = s.Value
			if len(c) > 12 {
				c = c[:12]
			}
		case s.Key == "vcs.time" && d == "unknown" && s.Value != "":
			d = s.Value
		}
	}
	return
}
