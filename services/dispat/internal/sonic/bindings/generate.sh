#!/bin/sh
# Regenerate the client-facing ABI and the bonded deployment's expected code from the local Forge artifacts.
set -eu
cd "$(dirname "$0")"
artifacts=${DISPAT_SONIC_ARTIFACTS:-../../../../../contracts/sonic/out}
version=$(go list -m -f '{{.Version}}' github.com/ethereum/go-ethereum)
abigen --version | grep -F "${version#v}-" >/dev/null
for name in Marketplace Escrow Reputation Stake Jury; do
    case "$name" in
        Marketplace) methods='escrow reputation getJob getAssignment claim releaseClaim confirm openJob commitResult reportFailure excuseFailure withdrawFunding dispute recordDisagreement getRound computeCommitment seal reveal isDisclosable accept isAcceptable expire cancel timeoutAssignment JobOpened stake jury jurorFee stakeFor locks disclosedAt challengers createdBlock challenge escalate finalize resolve announceInputs InputsAnnounced JobSilenced JobAccepted JobCancelled JobExpired JobDisputed MINIMUM_TRIO_STAKE_MULTIPLE silenced' ;;
        Escrow) methods='COMMISSION_BPS fund contributions credits withdraw refund isFunded treasury marketplace' ;;
        Reputation) methods='minerHistory clientScore clientHistory clientActivity marketplace' ;;
        Stake) methods='UNBONDING_SECONDS MINIMUM_JUROR_BOND deposit requestWithdraw withdraw setJurorBond free locked unbonding unbondingAt credits jurorBond seatLocked bondBefore totalBonded JurorBonded JUROR_RELEASE_SECONDS releaseJurorBond releasingBond releaseAt lockableBond totalBondedBefore JURY_CODE_HASH jury marketplace totalReleasing JurorBondReleasing JurorBondReleased' ;;
        Jury) methods='JURY_SIZE APPEAL_SIZE JUROR_LOCK_MULTIPLE NO_INPUTS draw ticketKey claimSeat seatJury commitVote voteCommitment revealVote rule appeal close verdict getCase getRound getSeats SeedDrawn JurorDrawn VoteRevealed SEED_SECONDS POOL_SEATS admit reserved reservations SEAT_FLOOR_DIVISOR SeedRescheduled SeedLapsed CaseFinal stake marketplace CaseOpened SeatsReserved SeatsReleased seatedCount revealedSeats' ;;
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
# The deployment check (internal/sonic/deployment.go) compares the code at every address of a bonded deployment
# with the runtime code this build deploys there. Rule, per contract: take deployedBytecode from the Forge
# artifact; write zero bytes over every immutableReferences range (32 bytes each) and every linkReferences range
# (20 bytes each, the link placeholder included); hash the result with keccak256. Those ranges are the only bytes
# a constructor or a linker writes per deployment, and the verifier zeroes the same ranges of the code it reads.
# bytecode_hash = "none" leaves only the compiler version in the metadata tail, so the tail is hashed as is; the
# script refuses artifacts built otherwise. Deployment.go carries the hashes and ranges the verifier needs;
# DeploymentCode.go carries the zeroed runtime codes for tests and the fake chain (no production code uses it).
node - "$artifacts" <<'EOF'
const fs = require("fs")
const path = require("path")
const artifacts = process.argv[2]
const contracts = [
    ["Marketplace", "DispatMarketplace"],
    ["Stake", "DispatStake"],
    ["Jury", "DispatJury"],
    ["Escrow", "DispatEscrow"],
    ["Reputation", "DispatReputation"],
    ["Settlement", "DispatBondedSettlement"],
]
const IMMUTABLE_BYTES = 32
const LINK_BYTES = 20
const ROUNDS = [
    0x0000000000000001n, 0x0000000000008082n, 0x800000000000808an, 0x8000000080008000n, 0x000000000000808bn,
    0x0000000080000001n, 0x8000000080008081n, 0x8000000000008009n, 0x000000000000008an, 0x0000000000000088n,
    0x0000000080008009n, 0x000000008000000an, 0x000000008000808bn, 0x800000000000008bn, 0x8000000000008089n,
    0x8000000000008003n, 0x8000000000008002n, 0x8000000000000080n, 0x000000000000800an, 0x800000008000000an,
    0x8000000080008081n, 0x8000000000008080n, 0x0000000080000001n, 0x8000000080008008n,
]
const ROTATIONS = [0, 1, 62, 28, 27, 36, 44, 6, 55, 20, 3, 10, 43, 25, 39, 41, 45, 15, 21, 8, 18, 2, 61, 56, 14]
const LANE = (1n << 64n) - 1n
const rotate = (lane, bits) => bits === 0 ? lane : ((lane << BigInt(bits)) | (lane >> BigInt(64 - bits))) & LANE
function permute(state) {
    for (const round of ROUNDS) {
        const columns = [0, 1, 2, 3, 4].map(x => state[x] ^ state[x + 5] ^ state[x + 10] ^ state[x + 15] ^ state[x + 20])
        for (let x = 0; x < 5; x++) {
            const mix = columns[(x + 4) % 5] ^ rotate(columns[(x + 1) % 5], 1)
            for (let y = 0; y < 25; y += 5) state[x + y] ^= mix
        }
        const moved = new Array(25)
        for (let x = 0; x < 5; x++) {
            for (let y = 0; y < 5; y++) moved[y + 5 * ((2 * x + 3 * y) % 5)] = rotate(state[x + 5 * y], ROTATIONS[x + 5 * y])
        }
        for (let y = 0; y < 25; y += 5) {
            for (let x = 0; x < 5; x++) state[x + y] = moved[x + y] ^ (~moved[(x + 1) % 5 + y] & LANE & moved[(x + 2) % 5 + y])
        }
        state[0] ^= round
    }
}
function keccak256(bytes) {
    const rate = 136
    const padded = Buffer.alloc((Math.floor(bytes.length / rate) + 1) * rate)
    bytes.copy(padded)
    padded[bytes.length] ^= 0x01
    padded[padded.length - 1] ^= 0x80
    const state = new Array(25).fill(0n)
    for (let block = 0; block < padded.length; block += rate) {
        for (let lane = 0; lane < rate / 8; lane++) state[lane] ^= padded.readBigUInt64LE(block + lane * 8)
        permute(state)
    }
    const digest = Buffer.alloc(32)
    for (let lane = 0; lane < 4; lane++) digest.writeBigUInt64LE(state[lane], lane * 8)
    return "0x" + digest.toString("hex")
}
if (keccak256(Buffer.alloc(0)) !== "0xc5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470") {
    throw new Error("keccak256 self-test failed")
}
const byStart = (left, right) => left[0].start - right[0].start
const ranges = list => list.map(range => `{Start: ${range.start}, Length: ${range.length}}`).join(", ")
const sources = new Map()
let compiler = ""
let tables = ""
let codes = ""
for (const [name, contract] of contracts) {
    const artifact = JSON.parse(fs.readFileSync(path.join(artifacts, `${contract}.sol`, `${contract}.json`), "utf8"))
    const settings = artifact.metadata.settings
    if (settings.metadata.bytecodeHash !== "none") throw new Error(`${contract} embeds a metadata hash: set bytecode_hash = "none"`)
    if (compiler !== "" && artifact.metadata.compiler.version !== compiler) throw new Error(`${contract} was built by another compiler`)
    compiler = artifact.metadata.compiler.version
    for (const [source, entry] of Object.entries(artifact.metadata.sources)) sources.set(source, entry.keccak256)
    const deployed = artifact.deployedBytecode
    const hex = deployed.object.replace(/^0x/, "").replace(/__\$[0-9a-f]{34}\$__/g, "0".repeat(2 * LINK_BYTES))
    if (!/^([0-9a-f]{2})+$/.test(hex)) throw new Error(`${contract} runtime code is not plain hexadecimal`)
    const code = Buffer.from(hex, "hex")
    const immutables = Object.values(deployed.immutableReferences || {}).map(list => [...list].sort((a, b) => a.start - b.start)).sort(byStart)
    const links = []
    for (const libraries of Object.values(deployed.linkReferences || {})) {
        for (const [library, list] of Object.entries(libraries)) links.push([library, [...list].sort((a, b) => a.start - b.start)])
    }
    links.sort((left, right) => left[0].localeCompare(right[0]))
    for (const [list, size] of [...immutables.map(list => [list, IMMUTABLE_BYTES]), ...links.map(([, list]) => [list, LINK_BYTES])]) {
        for (const range of list) {
            if (range.length !== size || range.start + range.length > code.length) throw new Error(`${contract} has an unexpected range`)
            code.fill(0, range.start, range.start + range.length)
        }
    }
    tables += `
	// ${name}Code is ${contract}'s runtime code.
	${name}Code = ExpectedCode{
		Contract:   "${contract}",
		Bytes:      ${code.length},
		MaskedHash: "${keccak256(code)}",
		Immutables: [][]CodeRange{${immutables.map(list => `{${ranges(list)}}`).join(", ")}},
		Links:      []LibraryLink{${links.map(([library, list]) => `{Library: "${library}", Ranges: []CodeRange{${ranges(list)}}}`).join(", ")}},
	}`
    codes += `
// ${name}Runtime is ${contract}'s runtime code with every immutable and link zeroed.
const ${name}Runtime = "0x${code.toString("hex")}"
`
}
const sourceList = [...sources.entries()].sort((left, right) => left[0].localeCompare(right[0]))
fs.writeFileSync("Deployment.go", `//go:build !tinygo

// Code generated by generate.sh. DO NOT EDIT.

package bindings

// CodeRange is a span of a runtime code that one deployment writes: an immutable or a library link.
type CodeRange struct{ Start, Length int }

// LibraryLink is where a runtime code holds a linked library's address.
type LibraryLink struct {
	Library string
	Ranges  []CodeRange
}

// ExpectedCode is the runtime code this build deploys for one contract: its length, the keccak256 of the code
// with every immutable and link range zeroed, each immutable's ranges (ordered by their first offset) and each
// library link's ranges. generate.sh states the rule.
type ExpectedCode struct {
	Contract   string
	Bytes      int
	MaskedHash string
	Immutables [][]CodeRange
	Links      []LibraryLink
}

// ContractSource is a Solidity source the expected codes were compiled from, with the keccak256 of its content.
type ContractSource struct{ Path, Keccak256 string }

// CompilerVersion is the solc build that compiled the expected codes.
const CompilerVersion = "${compiler}"

var (${tables}
)

// ContractSources are the sources of every expected code; the expectations are stale when one of them changed.
var ContractSources = []ContractSource{
${sourceList.map(([source, hash]) => `\t{Path: "${source}", Keccak256: "${hash}"},`).join("\n")}
}
`)
fs.writeFileSync("DeploymentCode.go", `//go:build !tinygo

// Code generated by generate.sh. DO NOT EDIT.

package bindings
${codes}`)
EOF
gofmt -w Deployment.go DeploymentCode.go
