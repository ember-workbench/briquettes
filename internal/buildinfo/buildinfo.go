// Package buildinfo reports the application's shared release and source identity.
package buildinfo

import "runtime/debug"

// Version and Revision are injected by release builds. Go module/VCS metadata
// supplies their values for go install and builds from a checkout.
var (
	Version  string
	Revision string
)

const (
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

// Current returns release metadata shared by the API and CLI build.
func Current() Info {
	build, _ := debug.ReadBuildInfo()
	return fromBuild(build, Version, Revision)
}

func fromBuild(build *debug.BuildInfo, version, revision string) Info {
	info := Info{Application: applicationName, Version: version, Revision: revision}
	if build != nil {
		if info.Version == "" && build.Main.Version != "" && build.Main.Version != "(devel)" {
			info.Version = build.Main.Version
		}
		for _, setting := range build.Settings {
			switch setting.Key {
			case "vcs.revision":
				if info.Revision == "" {
					info.Revision = setting.Value
				}
			case "vcs.modified":
				info.Modified = setting.Value == "true"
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
