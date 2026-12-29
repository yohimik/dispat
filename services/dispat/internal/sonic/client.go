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
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	publicJournalDirectoryError = "Sonic journal requires a private owner-only directory"
)

const (
	rpcTimeout              = 20 * time.Second
	unknownAddressError     = "Sonic address is missing, zero or malformed"
	invalidSignerError      = "Sonic signer must designate a local environment variable with a 32-byte hexadecimal private key"
	invalidRPCError         = "Sonic RPC requires a configured HTTPS endpoint or loopback HTTP endpoint"
	rpcConnectionError      = "Sonic RPC unavailable or configured chain ID differs from the network"
	invalidContractError    = "Sonic marketplace did not return valid escrow and reputation addresses"
	rpcReadFormat           = "Sonic contract read failed at %s: %w"
	chainMismatchFormat     = "%s: the endpoint reports chain %s"
	causeFormat             = "%s: %w"
	unansweredEndpointError = "the endpoint gave no answer"
	invalidJobIDError       = "Sonic job ID must be a nonzero 32-byte hexadecimal value"
	hexadecimalPrefix       = "0x"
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
	timing                     chainprofile.MiningTiming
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
	// unnamedJournalsAdopted is set once the unnamed journals of an earlier build were adopted; a failed attempt
	// is not remembered.
	unnamedJournalsAdopted atomic.Bool
	// treasury is the escrow's commission recipient once read: an immutable.
	treasury *common.Address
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
		return nil, fmt.Errorf(causeFormat, rpcConnectionError, endpointCause(err))
	}
	chainID, err := rpc.ChainID(ctx)
	if err != nil {
		rpc.Close()
		return nil, fmt.Errorf(causeFormat, rpcConnectionError, endpointCause(err))
	}
	if cfg.ChainID == 0 || chainID.Cmp(new(big.Int).SetUint64(cfg.ChainID)) != 0 {
		rpc.Close()
		return nil, fmt.Errorf(chainMismatchFormat, rpcConnectionError, chainID)
	}
	client := &Client{cfg: cfg, chainID: chainID, rpc: rpc, market: market, jobs: bindings.NewMarketplace(), rewards: bindings.NewEscrow(), history: bindings.NewReputation()}
	client.escrow, err = readContract(ctx, client, market, client.jobs.PackEscrow(), client.jobs.UnpackEscrow)
	if err == nil {
		client.reputation, err = readContract(ctx, client, market, client.jobs.PackReputation(), client.jobs.UnpackReputation)
	}
	if err != nil {
		rpc.Close()
		return nil, fmt.Errorf(causeFormat, invalidContractError, err)
	}
	if client.escrow == (common.Address{}) || client.reputation == (common.Address{}) || client.escrow == client.reputation {
		rpc.Close()
		return nil, errors.New(invalidContractError)
	}
	cfg.Log.Debug().Uint64("chain", cfg.ChainID).Str("marketplace", market.Hex()).Msg("Sonic marketplace connected")
	client.noteBuildTreasury(ctx)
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

// endpointCause keeps what the node answered, such as a revert reason, and drops a transport failure, whose text
// can carry the endpoint's address and the credentials in it.
func endpointCause(err error) error {
	var answer rpc.Error
	if errors.As(err, &answer) {
		return err
	}
	return errors.New(unansweredEndpointError)
}

func readContract[T any](ctx context.Context, c *Client, recipient common.Address, input []byte, decode func([]byte) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	c.cfg.Log.Trace().Str("contract", recipient.Hex()).Hex("selector", input[:4]).Msg("Reading Sonic contract")
	var zero T
	output, err := c.rpc.CallContract(ctx, ethereum.CallMsg{To: &recipient, Data: input}, nil)
	if err != nil {
		return zero, fmt.Errorf(rpcReadFormat, recipient.Hex(), endpointCause(err))
	}
	result, err := decode(output)
	if err != nil {
		return zero, fmt.Errorf(rpcReadFormat, recipient.Hex(), err)
	}
	return result, nil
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
	dir, err := c.journalDir()
	if err != nil {
		return "", err
	}
	return c.journalFile(dir, name), nil
}

// journalDir is the private folder of the Sonic journal, created on first use.
func (c *Client) journalDir() (string, error) {
	dir, err := c.journalFolderPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return dir, checkJournalFolder(dir)
}

// existingJournalDir is the journal folder where it exists, and whether it does; a read creates no folder.
func (c *Client) existingJournalDir() (string, bool, error) {
	dir, err := c.journalFolderPath()
	if err != nil {
		return "", false, err
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return dir, false, nil
	}
	return dir, true, checkJournalFolder(dir)
}

func (c *Client) journalFolderPath() (string, error) {
	if c.cfg.JournalDir != "" {
		return c.cfg.JournalDir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "dispat", "sonic"), nil
}

// checkJournalFolder refuses a journal folder other users can reach.
func checkJournalFolder(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New(publicJournalDirectoryError)
	}
	return nil
}

// journalFile names a journal of this client's chain in the journal folder.
func (c *Client) journalFile(dir, name string) string {
	return filepath.Join(dir, c.chainID.String()+"-"+name)
}
