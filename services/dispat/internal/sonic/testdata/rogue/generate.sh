#!/bin/sh
# Compiles Rogue.sol into fixtures.json, the creation code of each rogue contract, for anvil_deployment_test.go.
# FORGE names the forge command (default: forge); FORGE_FLAGS adds flags, such as --offline --use <solc>.
set -eu
cd "$(dirname "$0")"
project=$(mktemp -d)
trap 'rm -rf "$project"' EXIT
mkdir "$project/src"
cp Rogue.sol "$project/src/"
printf '[profile.default]\nsolc_version = "0.8.28"\nevm_version = "paris"\noptimizer = true\noptimizer_runs = 200\nbytecode_hash = "none"\n' >"$project/foundry.toml"
# shellcheck disable=SC2086
(cd "$project" && ${FORGE:-forge} build --quiet ${FORGE_FLAGS:-})
node - "$project/out/Rogue.sol" >fixtures.json <<'SCRIPT'
const fs = require("fs")
const folder = process.argv[2]
const fixtures = {}
for (const name of ["Installer", "SweepableVault", "RogueEscrow", "RogueSettlement"]) {
    fixtures[name] = JSON.parse(fs.readFileSync(`${folder}/${name}.json`, "utf8")).bytecode.object
}
console.log(JSON.stringify(fixtures, null, 2))
SCRIPT
