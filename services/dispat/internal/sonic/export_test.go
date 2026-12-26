//go:build !tinygo

package sonic

import (
	"context"

	"github.com/ethereum/go-ethereum/common"
)

// VoteCommitment is the vote commitment the client signs, for the local-chain tests that compare it with the jury's.
func VoteCommitment(ctx context.Context, c *Client, id [32]byte, round uint8, juror common.Address, digest, salt common.Hash) ([32]byte, error) {
	if err := c.bonded(ctx); err != nil {
		return [32]byte{}, err
	}
	return c.voteCommitment(id, round, juror, digest, salt), nil
}
