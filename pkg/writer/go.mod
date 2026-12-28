module github.com/yohimik/dispat/pkg/writer

go 1.27

require (
	github.com/pelletier/go-toml/v2 v2.2.4
	github.com/stretchr/testify v1.12.1
	github.com/yohimik/dispat/pkg/manifest v1.2.2-rc.3
	golang.org/x/mod v0.29.0
	gopkg.in/yaml.v3 v3.0.1
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

// Retracted for the same reason as pkg/scanner's v1.0.0-rc.3: the proxy's
// first copy of this version came from a rolled-back run and differs from
// the tag that finally shipped under this name.
retract v1.0.0-rc.2
