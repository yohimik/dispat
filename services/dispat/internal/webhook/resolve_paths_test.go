package webhook

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
)

func TestWorkspaceDeduplicatesRefusedAndActiveWebhookSettings(t *testing.T) {
	const (
		endpoint     = "https://example.invalid"
		name         = "deploy"
		badCondition = "=missing"
		warning      = "webhook env condition is invalid"
		api          = "api"
		sdk          = "sdk"
		once         = 1
	)
	var lines bytes.Buffer
	cfg := public.WebhookConfig{Name: name, URL: endpoint}
	invalid := cfg
	invalid.Env = badCondition
	both := []public.WebhookConfig{invalid, cfg}
	got := ResolveWorkspace(both, map[string][]public.WebhookConfig{api: both, sdk: both}, zerolog.New(&lines))
	require.Len(t, got, once)
	require.True(t, got[0].RunLevel)
	require.Equal(t, map[string]bool{api: true, sdk: true}, got[0].Packages)
	require.Equal(t, once, strings.Count(lines.String(), warning))
	require.Contains(t, lines.String(), name)
}
