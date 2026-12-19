//go:build !tinygo

package sonic

import (
	"encoding/hex"
	"math/big"

	"github.com/ethereum/go-ethereum/crypto"
)

const proposalDomain = "dispat:miner-proposal:v1"

// Separate the off-chain proof from transaction signatures. Hash each field
// independently to avoid ambiguous concatenation of variable-length inputs.
func proposalDigest(offer, name, key string) []byte {
	return crypto.Keccak256([]byte(proposalDomain), crypto.Keccak256([]byte(offer)), crypto.Keccak256([]byte(name)), crypto.Keccak256([]byte(key)))
}

// SignProposal ties the wallet claiming a job to its Git signing identity.
func (c *Client) SignProposal(offer, name, key string) (string, error) {
	signer, err := c.signer()
	if err != nil {
		return "", err
	}
	signature, err := crypto.Sign(proposalDigest(offer, name, key), signer)
	return hex.EncodeToString(signature), err
}

func IsValidProposal(offer, name, key, wallet, signature string) bool {
	address, err := parseAddress(wallet)
	if err != nil || address.Hex() != wallet || len(signature) != hex.EncodedLen(crypto.SignatureLength) {
		return false
	}
	sig, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	r := new(big.Int).SetBytes(sig[:crypto.DigestLength])
	s := new(big.Int).SetBytes(sig[crypto.DigestLength:crypto.RecoveryIDOffset])
	if !crypto.ValidateSignatureValues(sig[crypto.RecoveryIDOffset], r, s, true) {
		return false
	}
	pub, err := crypto.SigToPub(proposalDigest(offer, name, key), sig)
	return err == nil && crypto.PubkeyToAddress(*pub) == address
}
