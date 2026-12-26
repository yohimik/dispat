// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package config

// LoadPeerConfig reads the configuration a linked peer's checkout holds at its
// root, found the way composition finds it. It is for a checkout the current
// workspace has not composed yet, such as the one `dispat compute` just
// cloned: what the peer's own roster says belongs to the peer.
func LoadPeerConfig(root string) (*File, error) {
	path, err := peerConfigPath(root)
	if err != nil {
		return nil, err
	}
	return Load(path, nil)
}
