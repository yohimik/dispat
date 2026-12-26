// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRequireCredentialFreeURLAcceptsAnAccountAndRefusesASecret: a fleet link
// URL is committed in `.gitmodules`, so a password or a token in it is
// refused and never repeated, while a bare ssh account is who logs in and is
// accepted in both of git's ssh spellings.
func TestRequireCredentialFreeURLAcceptsAnAccountAndRefusesASecret(t *testing.T) {
	const secret = "hunter2"
	for _, accepted := range []string{
		"ssh://git@example.test/acme/sdk.git",
		"git@example.test:acme/sdk.git",
		"example.test:acme/sdk.git",
		"https://example.test/acme/sdk.git",
		"file:///srv/git/sdk.git",
		"/srv/git/sdk.git",
		"../sdk.git",
	} {
		assert.NoError(t, requireCredentialFreeURL(accepted), accepted)
	}
	for _, refused := range []struct {
		url, reason string
	}{
		{"https://deploy:" + secret + "@example.test/sdk.git", "carries user information"},
		{"ssh://git:" + secret + "@example.test/sdk.git", "carries user information"},
		{"https://" + secret + "@example.test/sdk.git", "could be a credential"},
		{"deploy:" + secret + "@example.test:acme/sdk.git", "with a password"},
		{"https://deploy:" + secret + "%zz@example.test/sdk.git", "not a URL dispat can read"},
	} {
		err := requireCredentialFreeURL(refused.url)
		require.Error(t, err, refused.url)
		assert.Contains(t, err.Error(), refused.reason, refused.url)
		assert.NotContains(t, err.Error(), secret, "the secret is never repeated")
	}
}
