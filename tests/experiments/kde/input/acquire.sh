#!/usr/bin/env bash
set -euo pipefail
[[ "$(uname -s)-$(uname -m)" == Linux-x86_64 ]] || { echo 'Use the approved amd64 Linux host' >&2; exit 1; }
scripts=$(cd "$(dirname "$0")" && pwd)
root=${1:?usage: acquire.sh ABSOLUTE_ROOT}
[[ "$root" = /* ]]
mkdir -p "$root/inputs/sources" "$root/runs"
isolated=$(mktemp -d)
trap 'rm -rf "$isolated"' EXIT
mkdir "$isolated/docker" "$isolated/home"
export HOME="$isolated/home" DOCKER_CONFIG="$isolated/docker" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null GIT_TERMINAL_PROMPT=0
unset GIT_CONFIG_COUNT GIT_CONFIG_PARAMETERS GIT_ASKPASS SSH_ASKPASS HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy DOCKER_AUTH_CONFIG
image=$(cat "$scripts/image.txt")
pull_image() {
    env HOME="$isolated/home" docker pull --platform linux/amd64 "$image"
}
if ! env HOME="$isolated/home" docker image inspect "$image" >/dev/null 2>&1; then pull_image; fi
[[ $(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image") == linux/amd64 ]]
while IFS=$'\t' read -r project upstream ref revision channel; do
    case "$project" in
        ci-utilities) target="$root/inputs/ci-utilities" ;;
        repo-metadata) target="$root/inputs/ci-utilities/repo-metadata" ;;
        *) target="$root/inputs/sources/$project" ;;
    esac
    if [[ ! -d "$target/.git" ]]; then
        [[ ! -e "$target" ]]
        stage=$(mktemp -d "${target%/*}/.source.XXXXXXXX")
        git -C "$stage" init -q
        git -C "$stage" -c credential.helper= -c http.extraHeader= -c http.followRedirects=false \
            fetch -q --depth=1 --no-tags "https://invent.kde.org/$upstream.git" "$ref"
        [[ $(git -C "$stage" rev-parse 'FETCH_HEAD^{commit}') == "$revision" ]]
        git -C "$stage" checkout -q --detach "$revision"
        [[ -z $(git -C "$stage" ls-files --stage | awk '$1 == "160000"') ]] || { echo "Unqualified submodule in $project" >&2; exit 1; }
        mv "$stage" "$target"
    fi
    [[ $(git -C "$target" rev-parse HEAD) == "$revision" ]]
    git -C "$target" diff --quiet HEAD --
    [[ -z $(git -C "$target" ls-files --stage | awk '$1 == "160000"') ]]
    if [[ "$project" == ci-utilities ]]; then
        extra=$(git -C "$target" ls-files --others | awk '$0 !~ /^repo-metadata(\/|$)/')
    else
        extra=$(git -C "$target" ls-files --others)
    fi
    [[ -z "$extra" ]] || { printf 'Unexpected input files in %s\n%s\n' "$project" "$extra" >&2; exit 1; }
    printf '%s %s %s\n' "$project" "$revision" "$(git -C "$target" rev-parse 'HEAD^{tree}')"
done < "$scripts/pins.tsv"
