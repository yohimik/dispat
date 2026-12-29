//go:build !tinygo

package sonic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

const (
	logPageBlocks          = 256
	maximumRecentJobs      = 128
	discoveryTimeout       = 2 * time.Minute
	cursorUnavailableError = "Sonic event cursor cannot be reconciled against the network"
	logUnavailableFormat   = "Sonic marketplace events unavailable for blocks %d..%d: %w"
	invalidJobError        = "Sonic marketplace returned an unknown job"
)

// ErrUnknownJob reports a job ID the marketplace has no record of.
var ErrUnknownJob = errors.New(invalidJobError)

type Job struct {
	ID, Client, Recipe, Policy, Run, Task, Status      string
	Result                                             [32]byte
	RewardWei                                          *big.Int
	TimeoutSeconds, ExpiresAt                          uint64
	Partition                                          uint32
	MinimumReputation, Matches, MaximumMiners, Attempt uint8
	Bonded                                             bool
	StakeMultiple                                      uint8
	ChallengeWindowSeconds                             uint64
}

func (c *Client) Job(ctx context.Context, id string) (Job, error) {
	hash, err := parseHash(id)
	if err != nil {
		return Job{}, err
	}
	entry, err := readContract(ctx, c, c.market, c.jobs.PackGetJob(hash), c.jobs.UnpackGetJob)
	if err != nil {
		return Job{}, err
	}
	states := [...]string{"missing", "open", "accepted", "cancelled", "expired", "challengeable", "disputed", "silenced"}
	if entry.Status == 0 || int(entry.Status) >= len(states) {
		return Job{}, ErrUnknownJob
	}
	spec := entry.Spec
	return Job{ID: hash.Hex(), Client: entry.Client.Hex(), Recipe: common.Hash(spec.Recipe).Hex(), Policy: common.Hash(spec.Policy).Hex(),
		Run: common.Hash(spec.Run).Hex(), Task: common.Hash(spec.Task).Hex(), Status: states[entry.Status], Result: entry.Result,
		RewardWei: spec.Reward, TimeoutSeconds: spec.Timeout, ExpiresAt: spec.ExpiresAt, Partition: spec.Partition,
		MinimumReputation: spec.MinimumReputation, Matches: spec.Matches, MaximumMiners: spec.MaximumMiners, Attempt: spec.Attempt,
		Bonded: spec.Bonded, StakeMultiple: spec.StakeMultiple, ChallengeWindowSeconds: spec.ChallengeWindow}, nil
}

type eventCursor struct {
	Height uint64
	Hash   common.Hash
	IDs    []common.Hash
}

func (c *Client) loadCursor(ctx context.Context, path string, head uint64) (eventCursor, uint64, error) {
	var cursor eventCursor
	contents, err := os.ReadFile(path)
	if err == nil {
		if err = json.Unmarshal(contents, &cursor); err != nil || len(cursor.IDs) > maximumRecentJobs {
			return eventCursor{}, 0, errors.New(cursorUnavailableError)
		}
		if cursor.Height <= head {
			header, err := c.rpc.HeaderByNumber(ctx, new(big.Int).SetUint64(cursor.Height))
			if err != nil {
				return eventCursor{}, 0, fmt.Errorf(causeFormat, cursorUnavailableError, endpointCause(err))
			}
			if header.Hash() == cursor.Hash {
				return cursor, cursor.Height + 1, nil
			}
		}
		c.cfg.Log.Warn().Msg("Sonic checkpoint changed. Rebuilding the marketplace event cursor")
	} else if !errors.Is(err, os.ErrNotExist) {
		return eventCursor{}, 0, err
	}
	from := c.cfg.FirstBlock
	lookback := c.miningTiming().DiscoveryLookbackBlocks
	if from == 0 && head >= lookback {
		from = head - lookback + 1
	}
	return eventCursor{}, from, nil
}

// Jobs keeps recent offers for interactive display. A caller tracking a particular assignment uses Job directly.
func (c *Client) Jobs(ctx context.Context) ([]Job, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	path, err := c.journalPath(c.market.Hex() + ".events")
	if err != nil {
		return nil, err
	}
	head, err := c.rpc.HeaderByNumber(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf(causeFormat, cursorUnavailableError, endpointCause(err))
	}
	if !head.Number.IsUint64() {
		return nil, errors.New(cursorUnavailableError)
	}
	height := head.Number.Uint64()
	cursor, from, err := c.loadCursor(ctx, path, height)
	if err != nil {
		return nil, err
	}
	metadata, err := bindings.MarketplaceMetaData.ParseABI()
	if err != nil {
		return nil, err
	}
	topic := metadata.Events[bindings.MarketplaceJobOpenedEventName].ID
	for from <= height {
		to := min(from+logPageBlocks-1, height)
		c.cfg.Log.Trace().Uint64("from", from).Uint64("to", to).Msg("Reading Sonic marketplace events")
		logs, err := c.rpc.FilterLogs(ctx, ethereum.FilterQuery{FromBlock: new(big.Int).SetUint64(from), ToBlock: new(big.Int).SetUint64(to), Addresses: []common.Address{c.market}, Topics: [][]common.Hash{{topic}}})
		if err != nil {
			return nil, fmt.Errorf(logUnavailableFormat, from, to, endpointCause(err))
		}
		for i := range logs {
			event, err := c.jobs.UnpackJobOpenedEvent(&logs[i])
			if err != nil || logs[i].Address != c.market || logs[i].Removed {
				return nil, errors.New(cursorUnavailableError)
			}
			cursor.IDs = append(cursor.IDs, event.JobId)
			if len(cursor.IDs) > maximumRecentJobs {
				cursor.IDs = cursor.IDs[1:]
			}
		}
		from = to + 1
		if to == height {
			break
		}
	}
	result := make([]Job, 0, len(cursor.IDs))
	for _, id := range cursor.IDs {
		job, err := c.Job(ctx, id.Hex())
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	cursor.Height = height
	cursor.Hash = head.Hash()
	data, err := json.Marshal(cursor)
	if err != nil {
		return nil, err
	}
	if err = fsx.WriteFileAtomic(path, data, 0600); err != nil {
		return nil, err
	}
	return result, nil
}
