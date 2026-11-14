// Package buildinfo reports the application's shared release and source identity.
package buildinfo

import "runtime/debug"

// Version and Revision are injected by release builds. Go module/VCS metadata
// supplies their values for go install and builds from a checkout.
var (
	// Version is the release version injected at build time, or empty for fallback.
	Version string
	// Revision is the source revision injected at build time, or empty for VCS fallback.
	Revision string
)

const (
	developmentModuleVersion = "(devel)"
	vcsRevisionSetting       = "vcs.revision"
	vcsModifiedSetting       = "vcs.modified"
	vcsModifiedTrueValue     = "true"

	developmentVersion = "devel"
	unknownRevision    = "unknown"
	applicationName    = "briquettes"
)

// Info describes a Briquettes executable, independently of its command name.
type Info struct {
	Application string `json:"application"`
	Version     string `json:"version"`
	Revision    string `json:"revision"`
	Modified    bool   `json:"modified"`
}

// Current returns release metadata for the Briquettes build.
func Current() Info {
	build, _ := debug.ReadBuildInfo()
	return fromBuild(build, Version, Revision)
}

func fromBuild(build *debug.BuildInfo, version, revision string) Info {
	info := Info{Application: applicationName, Version: version, Revision: revision}
	if build != nil {
		if info.Version == "" && build.Main.Version != "" && build.Main.Version != developmentModuleVersion {
			info.Version = build.Main.Version
		}
		for _, setting := range build.Settings {
			switch setting.Key {
			case vcsRevisionSetting:
				if info.Revision == "" {
					info.Revision = setting.Value
				}
			case vcsModifiedSetting:
				info.Modified = setting.Value == vcsModifiedTrueValue
			}
		}
	}
	if info.Version == "" {
		info.Version = developmentVersion
	}
	if info.Revision == "" {
		info.Revision = unknownRevision
	}
	return info
}
