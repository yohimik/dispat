// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
)

const setCatalogDir = "contracts/sonic/sets"

type setNetwork struct {
	Backend     string      `json:"backend"`
	ChainID     string      `json:"chainId"`
	GenesisHash common.Hash `json:"genesisHash"`
}

type setAsset struct {
	Kind            string         `json:"kind"`
	Symbol          string         `json:"symbol"`
	Decimals        *uint8         `json:"decimals"`
	Address         common.Address `json:"address,omitempty"`
	RuntimeCodeHash common.Hash    `json:"runtimeCodeHash,omitempty"`
}

type setContract struct {
	Address             common.Address `json:"address"`
	RuntimeCodeHash     common.Hash    `json:"runtimeCodeHash"`
	CreationBlock       string         `json:"creationBlock"`
	CreationBlockHash   common.Hash    `json:"creationBlockHash"`
	CreationTransaction common.Hash    `json:"creationTransaction"`
	Mechanism           string         `json:"mechanism"`
	Parent              string         `json:"parent,omitempty"`
}

type setTerms struct {
	Treasury          common.Address `json:"treasury"`
	CommissionKind    *uint8         `json:"commissionKind"`
	CommissionValue   string         `json:"commissionValue"`
	BondedTiming      string         `json:"bondedTiming"`
	TimeoutChargeBps  *uint16        `json:"timeoutChargeBps"`
	CommitterShareBps *uint16        `json:"committerShareBps"`
	BondedTerms       common.Hash    `json:"bondedTerms"`
}

type setEdge struct {
	From string `json:"from"`
	Name string `json:"name"`
	To   string `json:"to"`
}

type setManifestRecord struct {
	setNetwork
	ProtocolVersion uint16                 `json:"protocolVersion"`
	ArtifactID      string                 `json:"artifactId"`
	Status          string                 `json:"status"`
	Asset           setAsset               `json:"asset"`
	Contracts       map[string]setContract `json:"contracts"`
	Terms           setTerms               `json:"terms"`
	Edges           []setEdge              `json:"edges"`
}

type setManifest struct {
	SchemaVersion uint64              `json:"schemaVersion"`
	SetVersion    uint64              `json:"setVersion"`
	Deployments   []setManifestRecord `json:"deployments"`
}

type versionedSet struct {
	version uint64
	setManifestRecord
}

type setArtifact struct {
	protocol  uint16
	assetKind string
	roles     map[string]string // Role to constructor parent; empty parent means direct creation.
	edges     []setEdge
	verify    func(context.Context, bondedDeploymentReaderV1, versionedSet) (BondedV1Checkpoint, error)
}

type excludedSetAddress struct {
	network setNetwork
	address common.Address
}

type versionedSetCatalog struct {
	sets      []versionedSet
	artifacts map[string]setArtifact
	excluded  map[excludedSetAddress]struct{}
}

// loadVersionedSetCatalog takes a trusted compiled catalog and artifact table
// from its caller. The artifact table is copied shallowly. Each entry's roles
// map, edges slice and any state its verifier captures remain shared.
// A set should be marked stable only once its deployment is
// confirmed on chain. Default verification selects the highest stable version
// and never falls back when verification fails. There is no released filesystem
// or configuration entry point.
func loadVersionedSetCatalog(source fs.FS, artifacts map[string]setArtifact, excluded []excludedSetAddress) (*versionedSetCatalog, error) {
	entries, err := fs.ReadDir(source, setCatalogDir)
	if err != nil {
		return nil, fmt.Errorf("read versioned Sonic sets: %w", err)
	}
	catalog := &versionedSetCatalog{artifacts: maps.Clone(artifacts), excluded: make(map[excludedSetAddress]struct{}, len(excluded))}
	for _, address := range excluded {
		catalog.excluded[address] = struct{}{}
	}
	type networkAsset struct {
		network setNetwork
		asset   common.Address
	}
	type networkMarket struct {
		network setNetwork
		market  common.Address
	}
	markets := make(map[networkMarket]bool)
	for _, file := range entries {
		name := file.Name()
		number := strings.TrimSuffix(strings.TrimPrefix(name, "v"), ".json")
		version, err := strconv.ParseUint(number, 10, 64)
		if err != nil || version == 0 || name != fmt.Sprintf("v%d.json", version) || !file.Type().IsRegular() {
			return nil, fmt.Errorf("invalid Sonic set filename %q", name)
		}
		raw, err := fs.ReadFile(source, setCatalogDir+"/"+name)
		if err != nil {
			return nil, err
		}
		var manifest setManifest
		if err := decodeSetManifest(raw, &manifest); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if manifest.SchemaVersion != 1 || manifest.SetVersion != version || len(manifest.Deployments) == 0 {
			return nil, fmt.Errorf("%s: invalid schemaVersion, setVersion or deployments", name)
		}
		records := make(map[networkAsset]bool)
		for _, row := range manifest.Deployments {
			set := versionedSet{version, row}
			if err := catalog.validate(set); err != nil {
				return nil, fmt.Errorf("%s: %w", set.label(), err)
			}
			asset := networkAsset{row.setNetwork, row.Asset.Address}
			_, sharesMarket := markets[networkMarket{row.setNetwork, set.market()}]
			if records[asset] || sharesMarket {
				return nil, fmt.Errorf("%s: duplicate network/asset or ambiguous marketplace address", set.label())
			}
			records[asset] = true
			markets[networkMarket{row.setNetwork, set.market()}] = true
			catalog.sets = append(catalog.sets, set)
		}
	}
	return catalog, nil
}

func decodeSetManifest(raw []byte, dst *setManifest) error {
	scan := json.NewDecoder(bytes.NewReader(raw))
	scan.UseNumber()
	if err := checkSetJSON(scan, reflect.TypeFor[setManifest](), 0); err != nil {
		return err
	}
	if _, err := scan.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON after Sonic set manifest")
	}
	decode := json.NewDecoder(bytes.NewReader(raw))
	decode.DisallowUnknownFields()
	return decode.Decode(dst)
}

func checkSetJSON(dec *json.Decoder, schema reflect.Type, depth int) error {
	if depth > 16 {
		return errors.New("Sonic set manifest exceeds maximum JSON depth")
	}
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return errors.New("null is not valid Sonic set evidence")
	}
	switch token {
	case json.Delim('{'):
		if schema.Kind() != reflect.Map && schema.Kind() != reflect.Struct {
			return errors.New("unexpected object in Sonic set manifest")
		}
		keys := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if keys[name] {
				return fmt.Errorf("duplicate JSON field %q", name)
			}
			keys[name] = true
			var field reflect.Type
			if schema.Kind() == reflect.Map {
				field = schema.Elem()
			} else {
				field = setJSONField(schema, name)
			}
			if field == nil {
				return fmt.Errorf("unknown JSON field %q", name)
			}
			if err := checkSetJSON(dec, field, depth+1); err != nil {
				return err
			}
		}
	case json.Delim('['):
		if schema.Kind() != reflect.Slice {
			return errors.New("unexpected array in Sonic set manifest")
		}
		for dec.More() {
			if err := checkSetJSON(dec, schema.Elem(), depth+1); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = dec.Token()
	return err
}

func setJSONField(schema reflect.Type, name string) reflect.Type {
	for _, field := range reflect.VisibleFields(schema) {
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if tag == name && tag != "" {
			return field.Type
		}
	}
	return nil
}

func setDecimal(value string, positive bool, bits int) (*big.Int, bool) {
	n, ok := new(big.Int).SetString(value, 10)
	if !ok || n.String() != value || n.Sign() < 0 || positive && n.Sign() == 0 || n.BitLen() > bits {
		return nil, false
	}
	return n, true
}

func (s versionedSet) market() common.Address { return s.Contracts["marketplace"].Address }

func (s versionedSet) label() string {
	return fmt.Sprintf("%s network %s/%s set v%d (%s)", s.Backend, s.ChainID, s.GenesisHash, s.version, s.market())
}

func (c *versionedSetCatalog) validate(s versionedSet) error {
	if _, ok := setDecimal(s.ChainID, true, 64); !ok || s.Backend != "sonic" || s.GenesisHash == (common.Hash{}) {
		return errors.New("invalid backend, chainId or genesisHash")
	}
	switch s.Status {
	case "candidate", "stable", "retired":
	default:
		return errors.New("unknown deployment status")
	}
	if _, denied := c.excluded[excludedSetAddress{s.setNetwork, s.market()}]; denied {
		return fmt.Errorf("test marketplace %s is excluded", s.market())
	}
	artifact, ok := c.artifacts[s.ArtifactID]
	if !ok || s.ProtocolVersion == 0 || s.ProtocolVersion != artifact.protocol || s.Asset.Kind != artifact.assetKind {
		return fmt.Errorf("unknown or unsupported artifact %q for protocol or asset", s.ArtifactID)
	}
	if err := s.Asset.validate(); err != nil {
		return err
	}
	if err := s.validateContracts(artifact); err != nil {
		return err
	}
	terms, err := s.nativeTerms()
	if err != nil {
		return err
	}
	if s.Asset.Kind == "native" {
		if _, err := verifyBondedTimeoutTermsV1(terms); err != nil {
			return err
		}
	}
	if !sameSetEdges(s.Edges, artifact.edges) {
		return errors.New("artifact edges differ from approved links and peers")
	}
	return nil
}

func (a setAsset) validate() error {
	if a.Decimals == nil || a.Symbol == "" || strings.TrimSpace(a.Symbol) != a.Symbol {
		return errors.New("asset requires symbol and decimals")
	}
	switch a.Kind {
	case "native":
		if *a.Decimals == 18 && a.Address == (common.Address{}) && a.RuntimeCodeHash == (common.Hash{}) {
			return nil
		}
	case "erc20":
		if (*a.Decimals == 6 || *a.Decimals == 18) && a.Address != (common.Address{}) && a.RuntimeCodeHash != (common.Hash{}) {
			return nil
		}
	}
	return errors.New("invalid asset identity or metadata")
}

func (s versionedSet) validateContracts(artifact setArtifact) error {
	if len(s.Contracts) != len(artifact.roles) || s.market() == (common.Address{}) {
		return errors.New("missing or unknown contract roles")
	}
	addresses := make(map[common.Address]bool)
	transactions := make(map[common.Hash]bool)
	for role, parent := range artifact.roles {
		part, exists := s.Contracts[role]
		_, validBlock := setDecimal(part.CreationBlock, true, 64)
		if !exists || part.Address == (common.Address{}) || addresses[part.Address] ||
			part.RuntimeCodeHash == (common.Hash{}) || !validBlock || part.CreationBlockHash == (common.Hash{}) ||
			part.CreationTransaction == (common.Hash{}) {
			return fmt.Errorf("missing or invalid %s contract evidence", role)
		}
		addresses[part.Address] = true
		if parent == "" {
			if part.Mechanism != "direct" || part.Parent != "" || transactions[part.CreationTransaction] {
				return fmt.Errorf("invalid %s direct creation", role)
			}
			transactions[part.CreationTransaction] = true
			continue
		}
		creator := s.Contracts[parent]
		if part.Mechanism != "constructor" || part.Parent != parent || part.CreationTransaction != creator.CreationTransaction ||
			part.CreationBlock != creator.CreationBlock || part.CreationBlockHash != creator.CreationBlockHash {
			return fmt.Errorf("invalid %s constructor creation", role)
		}
	}
	if s.Asset.Kind == "erc20" {
		token := s.Contracts["token"]
		if token.Address != s.Asset.Address || token.RuntimeCodeHash != s.Asset.RuntimeCodeHash {
			return errors.New("token contract disagrees with asset identity")
		}
	}
	if s.Contracts["treasury"].Address != s.Terms.Treasury {
		return errors.New("treasury contract disagrees with terms")
	}
	return nil
}

func sameSetEdges(got, want []setEdge) bool {
	if len(got) != len(want) {
		return false
	}
	counts := make(map[setEdge]int, len(want))
	for _, edge := range want {
		counts[edge]++
	}
	for _, edge := range got {
		if counts[edge] == 0 {
			return false
		}
		counts[edge]--
	}
	return true
}

func (s versionedSet) nativeTerms() (bondedTimeoutTermsV1, error) {
	terms := s.Terms
	value, validValue := setDecimal(terms.CommissionValue, false, 256)
	timing, validTiming := setDecimal(terms.BondedTiming, true, 256)
	if !validValue || !validTiming || terms.CommissionKind == nil || terms.TimeoutChargeBps == nil ||
		terms.CommitterShareBps == nil || terms.Treasury == (common.Address{}) || terms.BondedTerms == (common.Hash{}) {
		return bondedTimeoutTermsV1{}, errors.New("invalid immutable terms")
	}
	if _, err := bondedV1CommissionTerms(*terms.CommissionKind, value); err != nil {
		return bondedTimeoutTermsV1{}, err
	}
	return bondedTimeoutTermsV1{treasury: terms.Treasury, commissionKind: *terms.CommissionKind, commissionValue: value,
		packedTiming: timing, chargeBps: *terms.TimeoutChargeBps, committerShareBps: *terms.CommitterShareBps, bondedTerms: terms.BondedTerms}, nil
}

type setSelector struct {
	network    setNetwork
	asset      common.Address
	version    uint64
	address    common.Address
	historical bool
}

// Version and asset are internal selectors passed by tests. A retired record
// requires an exact historical version and address; defaults only consider stable rows.
func (c *versionedSetCatalog) selectSet(selector setSelector) (versionedSet, error) {
	if _, denied := c.excluded[excludedSetAddress{selector.network, selector.address}]; denied {
		return versionedSet{}, fmt.Errorf("test marketplace %s is excluded", selector.address)
	}
	var selected versionedSet
	for _, set := range c.sets {
		if set.setNetwork != selector.network || set.Asset.Address != selector.asset || set.version <= selected.version ||
			selector.address != (common.Address{}) && set.market() != selector.address {
			continue
		}
		if selector.version == 0 {
			if set.Status != "stable" || selector.historical {
				continue
			}
		} else if set.version != selector.version || set.Status == "retired" && (!selector.historical || selector.address == (common.Address{})) ||
			selector.historical && selector.address == (common.Address{}) {
			continue
		}
		selected = set
	}
	if selected.version == 0 {
		return versionedSet{}, fmt.Errorf("unknown or inconsistent Sonic set for %s/%s/%s version %d asset %s address %s",
			selector.network.Backend, selector.network.ChainID, selector.network.GenesisHash, selector.version, selector.asset, selector.address)
	}
	return selected, nil
}

type setSelectionKey struct {
	network setNetwork
	asset   common.Address
}

type setVersionChange struct {
	previous, current uint64
}

// State is held by the private caller. Begin a run with a fresh reported map;
// last can be carried across runs without touching job, nonce or duty storage.
type setSelectionState struct {
	mu       sync.Mutex
	last     map[setSelectionKey]uint64
	reported map[setSelectionKey]bool
}

func (state *setSelectionState) record(key setSelectionKey, version uint64) (setVersionChange, bool) {
	if state == nil {
		return setVersionChange{}, false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.last == nil {
		state.last = make(map[setSelectionKey]uint64)
	}
	if state.reported == nil {
		state.reported = make(map[setSelectionKey]bool)
	}
	previous := state.last[key]
	state.last[key] = version
	if previous == 0 || previous == version || state.reported[key] {
		return setVersionChange{}, false
	}
	state.reported[key] = true
	return setVersionChange{previous, version}, true
}

func (c *versionedSetCatalog) verifySet(ctx context.Context, reader bondedDeploymentReaderV1, selector setSelector) (versionedSet, BondedV1Checkpoint, error) {
	selected, err := c.selectSet(selector)
	if err != nil {
		return versionedSet{}, BondedV1Checkpoint{}, err
	}
	verify := c.artifacts[selected.ArtifactID].verify
	if reader == nil || verify == nil {
		return versionedSet{}, BondedV1Checkpoint{}, fmt.Errorf("%s: unverified or unsupported artifact %q", selected.label(), selected.ArtifactID)
	}
	checkpoint, err := verify(ctx, reader, selected)
	if err != nil {
		return versionedSet{}, BondedV1Checkpoint{}, fmt.Errorf("%s: %w", selected.label(), err)
	}
	if checkpoint.BlockHash == (common.Hash{}) {
		return versionedSet{}, BondedV1Checkpoint{}, fmt.Errorf("%s: unverified checkpoint", selected.label())
	}
	return selected, checkpoint, nil
}
