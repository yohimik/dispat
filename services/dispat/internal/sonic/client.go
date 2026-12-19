//go:build !tinygo

// Package sonic coordinates the native Dispat client with a configured Sonic marketplace.
package sonic

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	rpcTimeout           = 20 * time.Second
	unknownAddressError  = "Sonic address is missing, zero or malformed"
	invalidSignerError   = "Sonic signer must designate a local environment variable with a 32-byte hexadecimal private key"
	invalidRPCError      = "Sonic RPC requires a configured HTTPS endpoint or loopback HTTP endpoint"
	rpcConnectionError   = "Sonic RPC unavailable or configured chain ID differs from the network"
	invalidContractError = "Sonic marketplace did not return valid escrow and reputation addresses"
	rpcReadError         = "Sonic contract read failed at %s"
	invalidJobIDError    = "Sonic job ID must be a nonzero 32-byte hexadecimal value"
	hexadecimalPrefix    = "0x"
)

type Config struct {
	RPCEnv, SignerEnv, Marketplace, JournalDir string
	ChainID, FirstBlock                        uint64
	MaximumGasWei                              *big.Int
	Log                                        zerolog.Logger
}

type Account struct {
	Address                 string
	MinerScore, ClientScore uint8
	CompletedTasks          uint64
	// The account's record as a client: tasks it paid and disputes it filed.
	ClientCompletedTasks, ClientDisputes uint64
	CreditWei                            *big.Int
}

type Client struct {
	cfg                        Config
	rpc                        *ethclient.Client
	chainID                    *big.Int
	market, escrow, reputation common.Address
	jobs                       *bindings.Marketplace
	rewards                    *bindings.Escrow
	history                    *bindings.Reputation
	// The bonded contracts are read on first use.
	stake, jury common.Address
	vault       *bindings.Stake
	court       *bindings.Jury
}

func parseAddress(raw string) (common.Address, error) {
	address := common.HexToAddress(raw)
	if !common.IsHexAddress(raw) || address == (common.Address{}) {
		return common.Address{}, errors.New(unknownAddressError)
	}
	return address, nil
}

func parseHash(raw string) (common.Hash, error) {
	value := strings.TrimPrefix(raw, hexadecimalPrefix)
	if _, err := hex.DecodeString(value); len(value) != common.HashLength*2 || err != nil {
		return common.Hash{}, errors.New(invalidJobIDError)
	}
	hash := common.HexToHash(raw)
	if hash == (common.Hash{}) {
		return hash, errors.New(invalidJobIDError)
	}
	return hash, nil
}

func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	market, err := parseAddress(cfg.Marketplace)
	if err != nil {
		return nil, err
	}
	endpoint := os.Getenv(cfg.RPCEnv)
	address, err := url.Parse(endpoint)
	if err != nil || address.Hostname() == "" || address.User != nil || !(address.Scheme == "https" || address.Scheme == "http" && (address.Hostname() == "localhost" || address.Hostname() == "127.0.0.1" || address.Hostname() == "::1")) {
		return nil, errors.New(invalidRPCError)
	}
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	rpc, err := ethclient.DialContext(ctx, endpoint)
	if err != nil {
		return nil, errors.New(rpcConnectionError)
	}
	chainID, err := rpc.ChainID(ctx)
	if err != nil || cfg.ChainID == 0 || chainID.Cmp(new(big.Int).SetUint64(cfg.ChainID)) != 0 {
		rpc.Close()
		return nil, errors.New(rpcConnectionError)
	}
	client := &Client{cfg: cfg, chainID: chainID, rpc: rpc, market: market, jobs: bindings.NewMarketplace(), rewards: bindings.NewEscrow(), history: bindings.NewReputation()}
	client.escrow, err = readContract(ctx, client, market, client.jobs.PackEscrow(), client.jobs.UnpackEscrow)
	if err == nil {
		client.reputation, err = readContract(ctx, client, market, client.jobs.PackReputation(), client.jobs.UnpackReputation)
	}
	if err != nil || client.escrow == (common.Address{}) || client.reputation == (common.Address{}) || client.escrow == client.reputation {
		rpc.Close()
		return nil, errors.New(invalidContractError)
	}
	cfg.Log.Debug().Uint64("chain", cfg.ChainID).Str("marketplace", market.Hex()).Msg("Sonic marketplace connected")
	return client, nil
}

func (c *Client) Close() { c.rpc.Close() }

func (c *Client) signer() (*ecdsa.PrivateKey, error) {
	key, err := crypto.HexToECDSA(strings.TrimPrefix(os.Getenv(c.cfg.SignerEnv), hexadecimalPrefix))
	if err != nil {
		return nil, errors.New(invalidSignerError)
	}
	return key, nil
}

func (c *Client) wallet(raw string) (common.Address, error) {
	if raw != "" {
		return parseAddress(raw)
	}
	key, err := c.signer()
	if err != nil {
		return common.Address{}, err
	}
	return crypto.PubkeyToAddress(key.PublicKey), nil
}

func readContract[T any](ctx context.Context, c *Client, recipient common.Address, input []byte, decode func([]byte) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	c.cfg.Log.Trace().Str("contract", recipient.Hex()).Hex("selector", input[:4]).Msg("Reading Sonic contract")
	output, err := c.rpc.CallContract(ctx, ethereum.CallMsg{To: &recipient, Data: input}, nil)
	if err == nil {
		result, decodeErr := decode(output)
		if decodeErr == nil {
			return result, nil
		}
	}
	var zero T
	return zero, fmt.Errorf(rpcReadError, recipient.Hex())
}

func (c *Client) Account(ctx context.Context, wallet string) (Account, error) {
	address, err := c.wallet(wallet)
	if err != nil {
		return Account{}, err
	}
	result := Account{Address: address.Hex()}
	history, err := readContract(ctx, c, c.reputation, c.history.PackMinerHistory(address), c.history.UnpackMinerHistory)
	if err != nil {
		return Account{}, err
	}
	result.MinerScore, result.CompletedTasks = history.Score, history.CompletedTasks
	client, err := readContract(ctx, c, c.reputation, c.history.PackClientHistory(address), c.history.UnpackClientHistory)
	if err != nil {
		return Account{}, err
	}
	result.ClientScore, result.ClientCompletedTasks = client.Score, client.CompletedTasks
	activity, err := readContract(ctx, c, c.reputation, c.history.PackClientActivity(address), c.history.UnpackClientActivity)
	if err != nil {
		return Account{}, err
	}
	result.ClientDisputes = activity.Disputes
	result.CreditWei, err = readContract(ctx, c, c.escrow, c.rewards.PackCredits(address), c.rewards.UnpackCredits)
	return result, err
}

func (c *Client) journalPath(name string) (string, error) {
	dir := c.cfg.JournalDir
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "dispat", "sonic")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("Sonic journal requires a private owner-only directory")
	}
	return filepath.Join(dir, c.chainID.String()+"-"+name), nil
}
