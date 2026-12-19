package models

const (
	RuntimeDocker = "docker"
	RuntimeOS     = "os"
	BuildCommand  = "dispat:build"
)

type Runtime struct {
	Type  string        `json:"type"`
	Image string        `json:"image,omitempty"`
	Build *RuntimeBuild `json:"build,omitempty"`
}

type RuntimeBuild struct {
	Image      string            `json:"image"`
	Context    string            `json:"context,omitempty"`
	Dockerfile string            `json:"dockerfile,omitempty"`
	Target     string            `json:"target,omitempty"`
	Output     BuildOutput       `json:"output,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	Contexts   map[string]string `json:"contexts,omitempty"`
	Secrets    map[string]string `json:"secrets,omitempty"`
	Platforms  []string          `json:"platforms,omitempty"`
	CacheFrom  []string          `json:"cacheFrom,omitempty"`
	CacheTo    []string          `json:"cacheTo,omitempty"`
}

type BuildOutput struct {
	Type        string `json:"type"`
	Destination string `json:"destination,omitempty"`
}

type Runtimes struct {
	Scripts map[string]Runtime `json:"scripts,omitempty"`
	Stages  map[string]Runtime `json:"stages,omitempty"`
}
