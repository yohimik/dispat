#!/bin/sh
# Regenerate only the client-facing ABI from the local Forge artifacts.
set -eu
cd "$(dirname "$0")"
artifacts=../../../../../contracts/sonic/out
version=$(go list -m -f '{{.Version}}' github.com/ethereum/go-ethereum)
abigen --version | grep -F "${version#v}-" >/dev/null
for name in Marketplace Escrow Reputation Stake Jury; do
    case "$name" in
        Marketplace) methods='escrow reputation getJob getAssignment claim releaseClaim confirm openJob commitResult reportFailure excuseFailure withdrawFunding dispute recordDisagreement getRound computeCommitment seal reveal isDisclosable accept isAcceptable expire cancel timeoutAssignment JobOpened stake jury jurorFee stakeFor locks disclosedAt challengers createdBlock challenge escalate finalize resolve announceInputs InputsAnnounced JobSilenced' ;;
        Escrow) methods='COMMISSION_BPS fund contributions credits withdraw refund isFunded' ;;
        Reputation) methods='minerHistory clientScore clientHistory clientActivity' ;;
        Stake) methods='UNBONDING_SECONDS MINIMUM_JUROR_BOND deposit requestWithdraw withdraw setJurorBond free locked unbonding unbondingAt credits jurorBond seatLocked bondBefore totalBonded JurorBonded JUROR_RELEASE_SECONDS releaseJurorBond releasingBond releaseAt lockableBond totalBondedBefore' ;;
        Jury) methods='JURY_SIZE APPEAL_SIZE JUROR_LOCK_MULTIPLE NO_INPUTS draw ticketKey claimSeat seatJury commitVote voteCommitment revealVote rule appeal close verdict getCase getRound getSeats SeedDrawn JurorDrawn VoteRevealed SEED_SECONDS POOL_SEATS admit SeedRescheduled SeedLapsed CaseFinal' ;;
    esac
    path="$artifacts/Dispat$name.sol/Dispat$name.json"
    node -e '
        const names = new Set(process.argv[2].split(" "))
        const entries = require(process.argv[1]).abi.filter(entry => names.has(entry.name))
        if (entries.length !== names.size) throw new Error("Sonic contract ABI changed")
        console.log(JSON.stringify(entries))
    ' "$path" "$methods" >"$name.abi.tmp"
    abigen --v2 --abi "$name.abi.tmp" --pkg bindings --type "$name" --out "$name.tmp"
    {
        printf '//go:build !tinygo\n\n'
        cat "$name.tmp"
    } >"$name.go"
    rm -f "$name.tmp" "$name.abi.tmp"
done
