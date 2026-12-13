package version

// These variables are populated at build time via -ldflags.
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
	RepoURL   = "https://github.com/jyeager/wrtpulse"
)

// BuildInfo describes the running wrtpulse build.
type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"build_time"`
	RepoURL   string `json:"repo_url"`
}

// Info returns the current build metadata.
func Info() BuildInfo {
	return BuildInfo{
		Version:   Version,
		Commit:    Commit,
		BuildTime: BuildTime,
		RepoURL:   RepoURL,
	}
}
